package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/douglarek/hacknews/internal/canary"
	"github.com/douglarek/hacknews/internal/locales"
	"github.com/egoist/mygo/ui"
)

const (
	currentTestVersion = "0.1.0.20261229005635git.caefd23"
	newerTestVersion   = "0.1.0.20261229010326git.b100590"
)

type fakeUpdateClient struct {
	mu               sync.Mutex
	release          canary.Release
	latestErr        error
	downloadErr      error
	latestQueue      []canary.Release
	downloadErrQueue []error
	content          []byte
	latestCalls      int
	downloadCalls    int
	downloadVersions []string
}

func (f *fakeUpdateClient) Latest(context.Context) (canary.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latestCalls++
	if f.latestErr != nil {
		return canary.Release{}, f.latestErr
	}
	if len(f.latestQueue) > 0 {
		release := f.latestQueue[0]
		f.latestQueue = f.latestQueue[1:]
		return release, nil
	}
	return f.release, nil
}

func (f *fakeUpdateClient) Download(_ context.Context, rel canary.Release, dest string, progress func(done, total int64)) error {
	f.mu.Lock()
	f.downloadCalls++
	f.downloadVersions = append(f.downloadVersions, rel.Version)
	content := append([]byte(nil), f.content...)
	err := f.downloadErr
	if len(f.downloadErrQueue) > 0 {
		err = f.downloadErrQueue[0]
		f.downloadErrQueue = f.downloadErrQueue[1:]
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dest, content, 0o644); err != nil {
		return err
	}
	if progress != nil {
		progress(int64(len(content)), int64(len(content)))
	}
	return nil
}

func (f *fakeUpdateClient) calls() (latest, download int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.latestCalls, f.downloadCalls
}

func (f *fakeUpdateClient) setLatestErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latestErr = err
}

func (f *fakeUpdateClient) setDownloadErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloadErr = err
}

func (f *fakeUpdateClient) queueLatest(releases ...canary.Release) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latestQueue = append(f.latestQueue, releases...)
}

func (f *fakeUpdateClient) queueDownloadErrors(errs ...error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloadErrQueue = append(f.downloadErrQueue, errs...)
}

func (f *fakeUpdateClient) downloadVersionList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.downloadVersions...)
}

type fakeUpdateInstaller struct {
	mu         sync.Mutex
	can        bool
	canErr     error
	openErr    error
	installErr error
	opened     int
	installed  []string
	statusFn   func(ok bool, message string)
}

func (f *fakeUpdateInstaller) CanInstall() (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.can, f.canErr
}

func (f *fakeUpdateInstaller) OpenInstallSettings() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened++
	return f.openErr
}

func (f *fakeUpdateInstaller) Install(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.installErr != nil {
		return f.installErr
	}
	f.installed = append(f.installed, path)
	return nil
}

func (f *fakeUpdateInstaller) OnInstallStatus(fn func(ok bool, message string)) io.Closer {
	f.mu.Lock()
	f.statusFn = fn
	f.mu.Unlock()
	return closerFunc(func() error {
		f.mu.Lock()
		f.statusFn = nil
		f.mu.Unlock()
		return nil
	})
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

func (f *fakeUpdateInstaller) emitStatus(ok bool, message string) {
	f.mu.Lock()
	fn := f.statusFn
	f.mu.Unlock()
	if fn != nil {
		fn(ok, message)
	}
}

func (f *fakeUpdateInstaller) setCan(can bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.can = can
}

func (f *fakeUpdateInstaller) state() (opened int, installed []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened, append([]string(nil), f.installed...)
}

func withTestUpdater(t *testing.T, a *App, client updateClient, installer updateInstaller, current string) *updater {
	t.Helper()
	u := newUpdater(client, installer, current)
	u.updateDir = t.TempDir()
	a.updates = u
	return u
}

func openSettingsForUpdater(t *testing.T, a *App) *ui.Tester {
	t.Helper()
	tt := newShellTester(t, a, 900)
	openAccountPage(t, tt)
	waitFor(t, tt, "signed-out account page", func() bool {
		return a.account.state.Peek().kind == accountSignedOut
	})
	return tt
}

func TestAccountShowsVersionAndChecksForUpdates(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	client := &fakeUpdateClient{release: canary.Release{Version: currentTestVersion}}
	installer := &fakeUpdateInstaller{can: true}
	withTestUpdater(t, a, client, installer, currentTestVersion)
	tt := openSettingsForUpdater(t, a)

	for _, want := range []string{
		locales.SettingsUpdateTitle(),
		locales.SettingsUpdateCanary(),
		locales.SettingsUpdateVersion(currentTestVersion),
		locales.SettingsUpdateCanaryHint(),
		locales.SettingsUpdateIdle(),
		locales.SettingsUpdateCheck(),
	} {
		if !tt.HasText(want) {
			t.Errorf("account page is missing %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click(locales.SettingsUpdateCheck()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "up-to-date check", func() bool {
		return a.updates.phase.Peek() == updateUpToDate && tt.HasText(locales.SettingsUpdateUpToDate())
	})
	if latest, download := client.calls(); latest != 1 || download != 0 {
		t.Errorf("update calls = latest %d download %d, want 1/0", latest, download)
	}
	if !tt.HasText(locales.SettingsUpdateCheck()) {
		t.Error("check button is gone after an up-to-date check")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside bindings: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
}

func TestAccountDownloadsAndInstallsUpdate(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	release := canary.Release{
		Version: newerTestVersion,
		APKName: "hacknews-" + newerTestVersion + ".apk",
		Digest:  "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	client := &fakeUpdateClient{release: release, content: []byte("the canary apk")}
	installer := &fakeUpdateInstaller{can: false}
	u := withTestUpdater(t, a, client, installer, currentTestVersion)
	tt := openSettingsForUpdater(t, a)

	if err := tt.Click(locales.SettingsUpdateCheck()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "new canary build offered", func() bool {
		return a.updates.phase.Peek() == updateAvailable &&
			tt.HasText(locales.SettingsUpdateAvailable(newerTestVersion)) &&
			tt.HasText(locales.SettingsUpdateDownload())
	})

	// A previous download that was never installed must go before the new
	// release is fetched, along with any partial file.
	stale := filepath.Join(u.updateDir, "hacknews-0.1.0.20261228000000git.0000000.apk")
	partial := filepath.Join(u.updateDir, release.APKName+".part")
	for _, path := range []string{stale, partial} {
		if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click(locales.SettingsUpdateDownload()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "update downloaded", func() bool {
		return a.updates.phase.Peek() == updateReady && tt.HasText(locales.SettingsUpdateReady())
	})
	apkPath := filepath.Join(u.updateDir, release.APKName)
	got, err := os.ReadFile(apkPath)
	if err != nil {
		t.Fatalf("downloaded APK: %v", err)
	}
	if string(got) != "the canary apk" {
		t.Errorf("downloaded APK = %q", got)
	}
	for _, path := range []string{stale, partial} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("old update file %s still exists: %v", filepath.Base(path), err)
		}
	}

	if err := tt.Click(locales.SettingsUpdateInstall()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "install permission requested", func() bool {
		return a.updates.phase.Peek() == updateNeedsPermission && tt.HasText(locales.SettingsUpdatePermission())
	})
	if opened, installed := installer.state(); opened != 1 || len(installed) != 0 {
		t.Fatalf("without permission: opened %d, installed %v; want 1 and none", opened, installed)
	}

	installer.setCan(true)
	if err := tt.Click(locales.SettingsUpdateInstall()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "system installer opened", func() bool {
		return a.updates.phase.Peek() == updateInstalling && tt.HasText(locales.SettingsUpdateInstalling())
	})
	if opened, installed := installer.state(); opened != 1 || len(installed) != 1 || installed[0] != apkPath {
		t.Errorf("install calls: opened %d, installed %v; want 1 and [%s]", opened, installed, apkPath)
	}
	if latest, download := client.calls(); latest != 2 || download != 1 {
		t.Errorf("update calls = latest %d download %d, want 2/1", latest, download)
	}
}

func TestAccountHandlesInstallStatus(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ok        bool
		wantPhase updatePhase
		wantText  string
	}{
		{
			name:      "success",
			ok:        true,
			wantPhase: updateInstalled,
			wantText:  locales.SettingsUpdateInstalled(),
		},
		{
			name:      "failure",
			ok:        false,
			wantPhase: updateFailed,
			wantText:  locales.SettingsUpdateFailedInstall(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, _, _ := shellFixture(t)
			release := canary.Release{
				Version: newerTestVersion,
				APKName: "hacknews-" + newerTestVersion + ".apk",
			}
			client := &fakeUpdateClient{release: release, content: []byte("the canary apk")}
			installer := &fakeUpdateInstaller{can: true}
			u := withTestUpdater(t, a, client, installer, currentTestVersion)
			tt := openSettingsForUpdater(t, a)

			if err := tt.Click(locales.SettingsUpdateCheck()); err != nil {
				t.Fatal(err)
			}
			waitFor(t, tt, "new canary build offered", func() bool {
				return a.updates.phase.Peek() == updateAvailable
			})
			if err := tt.Click(locales.SettingsUpdateDownload()); err != nil {
				t.Fatal(err)
			}
			waitFor(t, tt, "update downloaded", func() bool {
				return a.updates.phase.Peek() == updateReady
			})
			if err := tt.Click(locales.SettingsUpdateInstall()); err != nil {
				t.Fatal(err)
			}
			waitFor(t, tt, "install session committed", func() bool {
				return a.updates.phase.Peek() == updateInstalling
			})
			apkPath := filepath.Join(u.updateDir, release.APKName)

			installer.emitStatus(tc.ok, "installer result")
			waitFor(t, tt, "install status applied", func() bool {
				return a.updates.phase.Peek() == tc.wantPhase && tt.HasText(tc.wantText)
			})
			if tc.ok {
				if u.apkPath != "" {
					t.Errorf("apkPath after success = %q, want empty", u.apkPath)
				}
				if _, ok := tt.AccessNamed(locales.SettingsUpdateInstall()); ok {
					t.Errorf("install button still shown after success: %v", tt.AccessAll())
				}
			} else {
				if u.apkPath != apkPath {
					t.Errorf("apkPath after failure = %q, want %q", u.apkPath, apkPath)
				}
				waitAccessNamed(t, tt, locales.SettingsUpdateInstall())
			}
		})
	}
}

func TestDownloadRefreshesTheReleaseWhenItChanges(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	oldRelease := canary.Release{
		Version: "0.1.0.20261230100000git.aaaaaaa",
		APKName: "hacknews-0.1.0.20261230100000git.aaaaaaa.apk",
	}
	newRelease := canary.Release{
		Version: "0.1.0.20261230110000git.bbbbbbb",
		APKName: "hacknews-0.1.0.20261230110000git.bbbbbbb.apk",
	}
	content := []byte("refreshed canary apk")
	client := &fakeUpdateClient{content: content}
	client.queueLatest(oldRelease, oldRelease, newRelease)
	client.queueDownloadErrors(errors.New("canary: download APK: HTTP 404 Not Found"))
	installer := &fakeUpdateInstaller{can: true}
	u := withTestUpdater(t, a, client, installer, currentTestVersion)
	tt := openSettingsForUpdater(t, a)

	if err := tt.Click(locales.SettingsUpdateCheck()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "first release offered", func() bool {
		return a.updates.phase.Peek() == updateAvailable &&
			tt.HasText(locales.SettingsUpdateAvailable(oldRelease.Version))
	})
	if err := tt.Click(locales.SettingsUpdateDownload()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "replacement release downloaded", func() bool {
		return a.updates.phase.Peek() == updateReady
	})
	if u.latestVersion.Peek() != newRelease.Version || u.release.Version != newRelease.Version {
		t.Errorf("release after replacement = latest %q, release %q; want %q",
			u.latestVersion.Peek(), u.release.Version, newRelease.Version)
	}
	got, err := os.ReadFile(filepath.Join(u.updateDir, newRelease.APKName))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(content) {
		t.Errorf("downloaded APK = %q, want %q", got, content)
	}
	if versions := client.downloadVersionList(); len(versions) != 2 ||
		versions[0] != oldRelease.Version || versions[1] != newRelease.Version {
		t.Errorf("Download versions = %v, want [%s %s]", versions, oldRelease.Version, newRelease.Version)
	}
	if latest, download := client.calls(); latest != 3 || download != 2 {
		t.Errorf("update calls = latest %d download %d, want 3/2", latest, download)
	}
}

func TestUpdaterCleansInstalledAndStaleAPKsOnStart(t *testing.T) {
	u := newUpdater(nil, nil, currentTestVersion)
	u.updateDir = t.TempDir()
	newer := "0.1.0.20261229020000git.fffffff"
	keep := "hacknews-" + newer + ".apk"
	for _, name := range []string{
		// Already installed: this is the build that is running now.
		"hacknews-" + currentTestVersion + ".apk",
		// An even older canary the reader never installed.
		"hacknews-0.1.0.20261228000000git.0000000.apk",
		// Partial download from an interrupted run.
		"hacknews-" + newer + ".apk.part",
		// A file from an older version of the updater.
		"old.apk",
		// This one is still newer than the running build: keep it.
		keep,
	} {
		if err := os.WriteFile(filepath.Join(u.updateDir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	u.cleanupCache()
	entries, err := os.ReadDir(u.updateDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != keep {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("files left after startup cleanup = %v, want only %s", names, keep)
	}
}

func TestAccountInstallsAlreadyDownloadedAPKWithoutDownloading(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	content := []byte("already downloaded canary apk")
	sum := sha256.Sum256(content)
	release := canary.Release{
		Version: newerTestVersion,
		APKName: "hacknews-" + newerTestVersion + ".apk",
		Digest:  hex.EncodeToString(sum[:]),
	}
	client := &fakeUpdateClient{release: release, content: content}
	installer := &fakeUpdateInstaller{can: true}
	u := withTestUpdater(t, a, client, installer, currentTestVersion)
	apkPath := filepath.Join(u.updateDir, release.APKName)
	if err := os.WriteFile(apkPath, content, 0o644); err != nil {
		t.Fatal(err)
	}
	tt := openSettingsForUpdater(t, a)

	if err := tt.Click(locales.SettingsUpdateCheck()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "cached APK offered for install", func() bool {
		return a.updates.phase.Peek() == updateReady &&
			tt.HasText(locales.SettingsUpdateReady()) &&
			tt.HasText(locales.SettingsUpdateInstall())
	})
	if latest, download := client.calls(); latest != 1 || download != 0 {
		t.Fatalf("after checking a cached APK: latest %d download %d, want 1/0", latest, download)
	}

	if err := tt.Click(locales.SettingsUpdateInstall()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "cached APK installed", func() bool {
		return a.updates.phase.Peek() == updateInstalling
	})
	if _, installed := installer.state(); len(installed) != 1 || installed[0] != apkPath {
		t.Errorf("installed = %v, want [%s]", installed, apkPath)
	}
	if latest, download := client.calls(); latest != 1 || download != 0 {
		t.Errorf("after installing a cached APK: latest %d download %d, want 1/0", latest, download)
	}
}

func TestAccountReplacesCorruptDownloadedAPK(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	content := []byte("good canary apk")
	sum := sha256.Sum256(content)
	release := canary.Release{
		Version: newerTestVersion,
		APKName: "hacknews-" + newerTestVersion + ".apk",
		Digest:  hex.EncodeToString(sum[:]),
	}
	client := &fakeUpdateClient{release: release, content: content}
	installer := &fakeUpdateInstaller{can: true}
	u := withTestUpdater(t, a, client, installer, currentTestVersion)
	apkPath := filepath.Join(u.updateDir, release.APKName)
	if err := os.WriteFile(apkPath, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	tt := openSettingsForUpdater(t, a)

	if err := tt.Click(locales.SettingsUpdateCheck()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "corrupt APK replaced by an offer to download", func() bool {
		return a.updates.phase.Peek() == updateAvailable &&
			tt.HasText(locales.SettingsUpdateAvailable(newerTestVersion))
	})
	if _, err := os.Stat(apkPath); !os.IsNotExist(err) {
		t.Errorf("corrupt APK still exists: %v", err)
	}
	if _, download := client.calls(); download != 0 {
		t.Errorf("check downloaded the corrupt APK instead of discarding it: %d", download)
	}

	if err := tt.Click(locales.SettingsUpdateDownload()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "fresh download ready", func() bool {
		return a.updates.phase.Peek() == updateReady
	})
	got, err := os.ReadFile(apkPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(content) {
		t.Errorf("downloaded APK = %q, want %q", got, content)
	}
}

func TestAccountUpdateFailuresCanBeRetried(t *testing.T) {
	a, _, _, _ := shellFixture(t)
	release := canary.Release{Version: newerTestVersion, APKName: "hacknews-" + newerTestVersion + ".apk"}
	client := &fakeUpdateClient{release: release}
	installer := &fakeUpdateInstaller{can: true}
	withTestUpdater(t, a, client, installer, currentTestVersion)
	tt := openSettingsForUpdater(t, a)

	client.setLatestErr(errors.New("offline"))
	if err := tt.Click(locales.SettingsUpdateCheck()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "check failure shown", func() bool {
		return a.updates.phase.Peek() == updateFailed && tt.HasText(locales.SettingsUpdateFailedCheck())
	})

	client.setLatestErr(nil)
	if err := tt.Click(locales.SettingsUpdateRetry()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "retried check finds the update", func() bool {
		return a.updates.phase.Peek() == updateAvailable
	})

	client.setDownloadErr(errors.New("connection dropped"))
	if err := tt.Click(locales.SettingsUpdateDownload()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "download failure shown", func() bool {
		return a.updates.phase.Peek() == updateFailed && tt.HasText(locales.SettingsUpdateFailedDownload())
	})

	client.setDownloadErr(nil)
	if err := tt.Click(locales.SettingsUpdateDownloadAgain()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "retried download ready", func() bool {
		return a.updates.phase.Peek() == updateReady
	})
	if latest, download := client.calls(); latest != 5 || download != 2 {
		t.Errorf("update calls = latest %d download %d, want 5/2", latest, download)
	}
}
