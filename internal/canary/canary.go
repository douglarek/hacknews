// Package canary reads Hacknews' rolling canary release from GitHub and
// downloads its APK.
package canary

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultRepo    = "douglarek/hacknews"
	defaultAPIBase = "https://api.github.com"
	assetPrefix    = "hacknews-"
	assetSuffix    = ".apk"
)

// ErrChecksumMismatch reports a downloaded APK that did not match the
// release's SHA-256 digest. The partial file has been removed.
var ErrChecksumMismatch = errors.New("canary: downloaded APK checksum mismatch")

// Release is the rolling canary release: its version, the APK to install,
// and the digest that APK must have.
type Release struct {
	Version     string
	Name        string
	APKName     string
	URL         string
	Size        int64
	Digest      string // lower-case hex SHA-256 of the APK
	PublishedAt time.Time
	Notes       string
}

// Client reads releases and downloads their assets from GitHub. The zero
// value is not usable; use NewClient, or set the fields for a test.
type Client struct {
	HTTP      *http.Client
	APIBase   string
	Repo      string
	UserAgent string
}

// NewClient returns a client for Hacknews' releases on GitHub.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 20 * time.Second},
		APIBase:   defaultAPIBase,
		Repo:      defaultRepo,
		UserAgent: "Hacknews-Canary-Updater",
	}
}

type releaseJSON struct {
	Name        string      `json:"name"`
	TagName     string      `json:"tag_name"`
	Body        string      `json:"body"`
	PublishedAt time.Time   `json:"published_at"`
	Assets      []assetJSON `json:"assets"`
}

type assetJSON struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Latest returns the rolling release published under the latest tag. The
// APK asset carries the rolling version in its file name, and the release
// digest is used to verify the download. Releases from before GitHub
// attached digests to assets are checked against their SHA256SUMS asset.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	base := strings.TrimRight(c.APIBase, "/")
	if base == "" {
		base = defaultAPIBase
	}
	repo := c.Repo
	if repo == "" {
		repo = defaultRepo
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/"+repo+"/releases/tags/latest", nil)
	if err != nil {
		return Release{}, err
	}
	c.setHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("canary: latest release: HTTP %s", resp.Status)
	}
	var body releaseJSON
	if err := json.Unmarshal(readLimited(resp.Body, 2<<20), &body); err != nil {
		return Release{}, fmt.Errorf("canary: decode latest release: %w", err)
	}
	apk, ok := findAPK(body.Assets)
	if !ok {
		return Release{}, errors.New("canary: latest release has no APK asset")
	}
	version, ok := VersionFromAPKName(apk.Name)
	if !ok {
		return Release{}, errors.New("canary: APK asset has no version")
	}
	digest, err := parseDigest(apk.Digest)
	if err != nil {
		return Release{}, err
	}
	if digest == "" {
		digest, err = c.digestFromSums(ctx, body.Assets, apk.Name)
		if err != nil {
			return Release{}, err
		}
	}
	if digest == "" {
		return Release{}, fmt.Errorf("canary: release has no SHA-256 digest for %s", apk.Name)
	}
	return Release{
		Version:     version,
		Name:        body.Name,
		APKName:     apk.Name,
		URL:         apk.BrowserDownloadURL,
		Size:        apk.Size,
		Digest:      digest,
		PublishedAt: body.PublishedAt,
		Notes:       body.Body,
	}, nil
}

func findAPK(assets []assetJSON) (assetJSON, bool) {
	for _, a := range assets {
		if strings.HasPrefix(a.Name, assetPrefix) && strings.HasSuffix(a.Name, assetSuffix) {
			return a, true
		}
	}
	return assetJSON{}, false
}

// VersionFromAPKName returns the rolling version in an APK asset name such
// as hacknews-0.1.0.20261229010326git.b100590.apk.
func VersionFromAPKName(name string) (string, bool) {
	if !strings.HasPrefix(name, assetPrefix) || !strings.HasSuffix(name, assetSuffix) {
		return "", false
	}
	version := strings.TrimSuffix(strings.TrimPrefix(name, assetPrefix), assetSuffix)
	if version == "" {
		return "", false
	}
	return version, true
}

func parseDigest(raw string) (string, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return "", nil
	}
	raw = strings.TrimPrefix(raw, "sha256:")
	if len(raw) != sha256.Size*2 {
		return "", fmt.Errorf("canary: unsupported asset digest %q", raw)
	}
	if _, err := hex.DecodeString(raw); err != nil {
		return "", fmt.Errorf("canary: unsupported asset digest %q", raw)
	}
	return raw, nil
}

// VerifyFile checks that the file at path has the release's SHA-256 digest.
// A mismatch is reported as ErrChecksumMismatch; a missing file or digest is
// another error.
func VerifyFile(path, digest string) error {
	want, err := parseDigest(digest)
	if err != nil {
		return err
	}
	if want == "" {
		return errors.New("canary: release has no APK digest")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return err
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, got, want)
	}
	return nil
}

// digestFromSums reads the SHA256SUMS asset of a release for the digest of
// name, for releases whose assets carry no digest of their own.
func (c *Client) digestFromSums(ctx context.Context, assets []assetJSON, name string) (string, error) {
	for _, a := range assets {
		if a.Name != "SHA256SUMS" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.BrowserDownloadURL, nil)
		if err != nil {
			return "", err
		}
		c.setHeaders(req)
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("canary: SHA256SUMS: HTTP %s", resp.Status)
		}
		scanner := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) == 2 && fields[1] == name {
				return parseDigest(fields[0])
			}
		}
		if err := scanner.Err(); err != nil {
			return "", err
		}
	}
	return "", nil
}

func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	agent := c.UserAgent
	if agent == "" {
		agent = "Hacknews-Canary-Updater"
	}
	req.Header.Set("User-Agent", agent)
}

// Download saves the release's APK at dest, verifying the release digest
// while it writes. The APK only appears at dest once it is complete and
// verified; progress is called after each read chunk with the bytes read so
// far and the total when known.
func (c *Client) Download(ctx context.Context, rel Release, dest string, progress func(done, total int64)) error {
	if rel.URL == "" {
		return errors.New("canary: release has no APK URL")
	}
	if rel.Digest == "" {
		return errors.New("canary: release has no APK digest")
	}
	if dir := filepath.Dir(dest); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Hacknews-Canary-Updater")
	client := *c.httpClient()
	// A 50 MB APK on a slow connection can take minutes; the check has its
	// own shorter timeout, this one only guards a stalled download.
	client.Timeout = 15 * time.Minute
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("canary: download APK: HTTP %s", resp.Status)
	}
	total := rel.Size
	if total <= 0 {
		total = resp.ContentLength
	}
	tmp := dest + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	cleanup := func() {
		out.Close()
		os.Remove(tmp)
	}
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var done int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				cleanup()
				return werr
			}
			hasher.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanup()
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, rel.Digest) {
		os.Remove(tmp)
		return fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, got, rel.Digest)
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// VersionStamp returns the UTC build time encoded in a rolling version such
// as 0.1.0.20261229010326git.b100590, or false when the version has none.
func VersionStamp(version string) (time.Time, bool) {
	m := rollingStamp.FindStringSubmatch(version)
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.Parse("20060102150405", m[1])
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

var rollingStamp = regexp.MustCompile(`(?:^|[.-])(\d{14})git\.`)

// Newer reports whether latest is a newer rolling build than current. When
// current is not a rolling version (a development build, say), any rolling
// release is offered. A rolling release stamped no later than an installed
// rolling build is not offered, so a newer development install is not sent
// back to an older release.
func Newer(current, latest string) bool {
	if latest == "" || latest == current {
		return false
	}
	lt, lok := VersionStamp(latest)
	ct, cok := VersionStamp(current)
	switch {
	case lok && cok:
		return lt.After(ct)
	case lok:
		return true
	default:
		return latest != current
	}
}

func readLimited(r io.Reader, limit int64) []byte {
	b, _ := io.ReadAll(io.LimitReader(r, limit))
	return b
}
