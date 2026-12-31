package canary

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testVersion = "0.1.0.20261229010326git.b100590"

// releaseServer serves the rolling release's checksum and APK assets for a
// test. The checksum file is the stable asset the client reads instead of
// GitHub's cached release API.
type releaseServer struct {
	*httptest.Server
	apk        []byte
	sums       []byte
	sumsStatus int
	apkStatus  int
}

func newReleaseServer(t *testing.T, apk string) *releaseServer {
	t.Helper()
	rs := &releaseServer{
		apk:        []byte(apk),
		sumsStatus: http.StatusOK,
		apkStatus:  http.StatusOK,
	}
	rs.setSums(fmt.Sprintf("%x  hacknews-%s.apk\n", sha256.Sum256(rs.apk), testVersion))
	rs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/douglarek/hacknews/releases/download/latest/SHA256SUMS":
			if rs.sumsStatus != http.StatusOK {
				http.Error(w, "no checksums", rs.sumsStatus)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write(rs.sums)
		case "/douglarek/hacknews/releases/download/latest/hacknews-" + testVersion + ".apk":
			if rs.apkStatus != http.StatusOK {
				http.Error(w, "no APK", rs.apkStatus)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.android.package-archive")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(rs.apk)))
			_, _ = w.Write(rs.apk)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(rs.Close)
	return rs
}

func (rs *releaseServer) setSums(s string) {
	rs.sums = []byte(s)
}

func testClient(rs *releaseServer) *Client {
	return &Client{HTTP: rs.Client(), WebBase: rs.URL, Repo: "douglarek/hacknews"}
}

func TestLatestFromSumsAndDownload(t *testing.T) {
	rs := newReleaseServer(t, "the apk bytes")
	client := testClient(rs)

	rel, err := client.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != testVersion {
		t.Errorf("version = %q, want %q", rel.Version, testVersion)
	}
	if rel.APKName != "hacknews-"+testVersion+".apk" {
		t.Errorf("APK name = %q", rel.APKName)
	}
	wantSum := fmt.Sprintf("%x", sha256.Sum256(rs.apk))
	if rel.Digest != wantSum {
		t.Errorf("digest = %q, want %q", rel.Digest, wantSum)
	}
	wantURL := rs.URL + "/douglarek/hacknews/releases/download/latest/hacknews-" + testVersion + ".apk"
	if rel.URL != wantURL {
		t.Errorf("APK URL = %q, want %q", rel.URL, wantURL)
	}

	dest := filepath.Join(t.TempDir(), "updates", rel.APKName)
	var lastDone, lastTotal int64
	err = client.Download(context.Background(), rel, dest, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(rs.apk) {
		t.Errorf("downloaded %q, want %q", got, rs.apk)
	}
	if lastDone != int64(len(rs.apk)) || lastTotal != int64(len(rs.apk)) {
		t.Errorf("progress ended at %d/%d, want %d/%d", lastDone, lastTotal, len(rs.apk), len(rs.apk))
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Errorf("partial file still exists: %v", err)
	}
}

func TestLatestPicksNewestAPKFromSums(t *testing.T) {
	rs := newReleaseServer(t, "the apk bytes")
	newerVersion := "0.1.0.20261230000000git.c000001"
	oldSum := sha256.Sum256(rs.apk)
	newSum := sha256.Sum256([]byte("newer apk"))
	rs.setSums(fmt.Sprintf(
		"%x  hacknews-%s.apk\n%x  hacknews-%s.aab\n%x *hacknews-%s.apk\n",
		oldSum, testVersion, oldSum, testVersion, newSum, newerVersion,
	))
	rel, err := testClient(rs).Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != newerVersion || rel.APKName != "hacknews-"+newerVersion+".apk" ||
		rel.Digest != fmt.Sprintf("%x", newSum) {
		t.Errorf("latest = %+v, want the newer APK from the checksum file", rel)
	}
}

func TestDownloadRejectsWrongDigest(t *testing.T) {
	rs := newReleaseServer(t, "the apk bytes")
	client := testClient(rs)
	rel, err := client.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Change the served bytes after the metadata was read.
	rs.apk = []byte("tampered bytes")
	dest := filepath.Join(t.TempDir(), rel.APKName)
	err = client.Download(context.Background(), rel, dest, nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("download error = %v, want checksum mismatch", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Errorf("unverified APK at destination: %v", err)
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Errorf("partial file left behind: %v", err)
	}
}

func TestLatestReportsHTTPFailure(t *testing.T) {
	rs := newReleaseServer(t, "the apk bytes")
	rs.sumsStatus = http.StatusForbidden
	if _, err := testClient(rs).Latest(context.Background()); err == nil {
		t.Fatal("latest succeeded on a 403")
	}
}

func TestReleaseWithoutAPKOrChecksum(t *testing.T) {
	rs := newReleaseServer(t, "the apk bytes")
	rs.setSums("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  hacknews-0.1.0.aab\n")
	if _, err := testClient(rs).Latest(context.Background()); err == nil {
		t.Fatal("latest succeeded without an APK")
	}
}

func TestNewer(t *testing.T) {
	earlier := "0.1.0.20261229010326git.b100590"
	later := "0.1.0.20261229010400git.c000001"
	for _, tc := range []struct {
		current, latest string
		want            bool
	}{
		{earlier, earlier, false},
		{earlier, later, true},
		{later, earlier, false},
		{"0.1.0", earlier, true},
		{"dev", earlier, true},
		{"", earlier, true},
		{"v1", "v2", true},
		{"v1", "v1", false},
	} {
		if got := Newer(tc.current, tc.latest); got != tc.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestVersionStamp(t *testing.T) {
	stamp, ok := VersionStamp(testVersion)
	if !ok {
		t.Fatal("rolling version has no stamp")
	}
	if got := stamp.Format("2006-01-02T15:04:05Z"); got != "2026-12-29T01:03:26Z" {
		t.Errorf("stamp = %s", got)
	}
	for _, bad := range []string{"", "0.1.0", "dev", "0.1.0.2026122901032git.abcdef0"} {
		if _, ok := VersionStamp(bad); ok {
			t.Errorf("VersionStamp(%q) = true", bad)
		}
	}
}

func TestVersionFromAPKName(t *testing.T) {
	version, ok := VersionFromAPKName("hacknews-" + testVersion + ".apk")
	if !ok || version != testVersion {
		t.Errorf("VersionFromAPKName = %q, %v; want %q, true", version, ok, testVersion)
	}
	for _, name := range []string{
		"",
		"hacknews-.apk",
		"hacknews-" + testVersion + ".aab",
		"something-else.apk",
	} {
		if _, ok := VersionFromAPKName(name); ok {
			t.Errorf("VersionFromAPKName(%q) = true, want false", name)
		}
	}
}

func TestVerifyFile(t *testing.T) {
	content := []byte("downloaded apk bytes")
	path := filepath.Join(t.TempDir(), "update.apk")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	if err := VerifyFile(path, "sha256:"+digest); err != nil {
		t.Errorf("VerifyFile on a matching file: %v", err)
	}
	if err := VerifyFile(path, strings.Repeat("0", sha256.Size*2)); !errors.Is(err, ErrChecksumMismatch) {
		t.Errorf("VerifyFile on a wrong digest = %v, want checksum mismatch", err)
	}
	if err := VerifyFile(filepath.Join(t.TempDir(), "missing.apk"), digest); err == nil {
		t.Error("VerifyFile on a missing file succeeded")
	}
	if err := VerifyFile(path, ""); err == nil {
		t.Error("VerifyFile without a digest succeeded")
	}
}
