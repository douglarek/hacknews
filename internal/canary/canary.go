// Package canary reads Hacknews' rolling canary release from GitHub and
// downloads its APK.
package canary

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultRepo    = "douglarek/hacknews"
	defaultWebBase = "https://github.com"
	assetPrefix    = "hacknews-"
	assetSuffix    = ".apk"
	sumsAsset      = "SHA256SUMS"
)

// ErrChecksumMismatch reports a downloaded APK that did not match the
// release's SHA-256 digest. The partial file has been removed.
var ErrChecksumMismatch = errors.New("canary: downloaded APK checksum mismatch")

// Release is the rolling canary release: its version, the APK to install,
// and the digest that APK must have.
type Release struct {
	Version string
	APKName string
	URL     string
	Size    int64
	Digest  string // lower-case hex SHA-256 of the APK
}

// Client reads releases and downloads their assets from GitHub. The zero
// value is not usable; use NewClient, or set the fields for a test.
type Client struct {
	HTTP      *http.Client
	WebBase   string
	Repo      string
	UserAgent string
}

// NewClient returns a client for Hacknews' releases on GitHub.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 20 * time.Second},
		WebBase:   defaultWebBase,
		Repo:      defaultRepo,
		UserAgent: "Hacknews-Canary-Updater",
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Latest returns the rolling release published under the latest tag. It
// reads the stable SHA256SUMS asset directly instead of GitHub's release
// API: the API response is cached for up to a minute, while CI replaces the
// release and its assets on every master build. That could hand the app a
// cached release whose APK URL is already gone. The download URL carries no
// such cache, and the checksum file names the release's current APK.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	base := strings.TrimRight(c.WebBase, "/")
	if base == "" {
		base = defaultWebBase
	}
	repo := c.Repo
	if repo == "" {
		repo = defaultRepo
	}
	releaseBase := base + "/" + repo + "/releases/download/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseBase+"/"+sumsAsset, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "text/plain,application/octet-stream")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("User-Agent", c.agent())
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("canary: SHA256SUMS: HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Release{}, fmt.Errorf("canary: read SHA256SUMS: %w", err)
	}
	apkName, version, digest, ok := parseSHA256SUMS(data)
	if !ok {
		return Release{}, errors.New("canary: SHA256SUMS has no APK with a version and checksum")
	}
	return Release{
		Version: version,
		APKName: apkName,
		URL:     releaseBase + "/" + url.PathEscape(apkName),
		Digest:  digest,
	}, nil
}

// parseSHA256SUMS returns the newest rolling APK named in a sha256sum file,
// its version and its digest. Other files, such as the AAB, are ignored.
func parseSHA256SUMS(data []byte) (apkName, version, digest string, ok bool) {
	var bestStamp time.Time
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		sum, err := parseDigest(fields[0])
		if err != nil || sum == "" {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		v, valid := VersionFromAPKName(name)
		if !valid {
			continue
		}
		stamp, stamped := VersionStamp(v)
		if apkName == "" || (stamped && (bestStamp.IsZero() || stamp.After(bestStamp))) {
			apkName, version, digest = name, v, sum
			bestStamp = stamp
		}
	}
	return apkName, version, digest, apkName != ""
}

func (c *Client) agent() string {
	if c.UserAgent != "" {
		return c.UserAgent
	}
	return "Hacknews-Canary-Updater"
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
