package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/douglarek/hacknews/internal/canary"
	apkinstall "github.com/douglarek/hacknews/modules/installer"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// updatePhase is where the in-app canary update is.
type updatePhase uint8

const (
	updateIdle updatePhase = iota
	updateChecking
	updateUpToDate
	updateAvailable
	updateDownloading
	updateReady
	updateNeedsPermission
	updateInstalling
	updateInstalled
	updateFailed
)

// updateFailure names what the last failed update step was, so the button
// after it retries the same step.
type updateFailure uint8

const (
	updateNoFailure updateFailure = iota
	updateCheckFailed
	updateDownloadFailed
	updateChecksumFailed
	updateInstallFailed
)

// updateClient is the part of internal/canary the updater uses.
type updateClient interface {
	Latest(ctx context.Context) (canary.Release, error)
	Download(ctx context.Context, rel canary.Release, dest string, progress func(done, total int64)) error
}

// updateInstaller is the part of the native installer module the updater
// uses.
type updateInstaller interface {
	CanInstall() (bool, error)
	OpenInstallSettings() error
	Install(path string) error
	OnInstallStatus(f func(ok bool, message string)) io.Closer
}

// updater owns the canary update state of one app. It lives on App so a
// download started from the account page continues when the reader leaves
// it, and its signals are read by the account page whenever it is built.
type updater struct {
	client    updateClient
	installer updateInstaller
	// currentVersion is the versionName of the running build.
	currentVersion string
	// updateDir holds downloaded APKs; empty resolves to the app cache's
	// updates directory when the first download starts.
	updateDir string

	phase         *ui.Signal[updatePhase]
	failure       *ui.Signal[updateFailure]
	latestVersion *ui.Signal[string]
	progress      *ui.Signal[float32]

	release     canary.Release
	apkPath     string
	checking    bool
	downloading bool
	installSub  io.Closer
}

func newUpdater(client updateClient, installer updateInstaller, currentVersion string) *updater {
	if currentVersion == "" {
		currentVersion = "dev"
	}
	u := &updater{
		client:         client,
		installer:      installer,
		currentVersion: currentVersion,
		phase:          ui.NewSignal(updateIdle),
		failure:        ui.NewSignal(updateNoFailure),
		latestVersion:  ui.NewSignal(""),
		progress:       ui.NewSignal[float32](0),
	}
	u.subscribeInstaller()
	return u
}

// newDefaultUpdater makes the updater the app uses: the GitHub release
// client and the current build's version. The native installer is attached
// in Setup, once the app's native side is running.
func newDefaultUpdater() *updater {
	return newUpdater(canary.NewClient(), nil, mygo.App.Version())
}

// connectInstaller attaches Android's package installer. On a platform
// without it the updater stays unavailable and its section is not shown.
func (u *updater) connectInstaller() {
	if u == nil || u.installer != nil {
		return
	}
	if inst, err := apkinstall.NewInstaller(); err == nil && inst != nil {
		u.installer = inst
		u.subscribeInstaller()
	}
}

// subscribeInstaller keeps one subscription for the installer's final
// results. The native module calls it on Go's main thread, so the signals
// below are safe to write there.
func (u *updater) subscribeInstaller() {
	if u == nil || u.installer == nil || u.installSub != nil {
		return
	}
	u.installSub = u.installer.OnInstallStatus(u.onInstallStatus)
}

// onInstallStatus handles the PackageInstaller session's final result. A
// successful install leaves this process running the old build until the
// app restarts; a failure keeps the downloaded APK so the install can be
// retried from the same button.
func (u *updater) onInstallStatus(ok bool, _ string) {
	if u == nil {
		return
	}
	if !ok {
		u.failure.Set(updateInstallFailed)
		u.phase.Set(updateFailed)
		return
	}
	u.apkPath = ""
	u.failure.Set(updateNoFailure)
	u.phase.Set(updateInstalled)
}

// available reports whether this build can install updates in the app.
func (u *updater) available() bool {
	return u != nil && u.client != nil && u.installer != nil
}

// check fetches the latest rolling release and compares its version with
// this build. It posts the answer back through the page's context, so the
// signals are written on the main thread.
func (u *updater) check(c *ui.Context) {
	if u == nil || u.client == nil || u.checking || u.downloading {
		return
	}
	u.checking = true
	u.failure.Set(updateNoFailure)
	u.phase.Set(updateChecking)
	client := u.client
	current := u.currentVersion
	// Find a previously downloaded copy before going to the network, so an
	// update that is already in the cache only needs its digest checked.
	dir, _ := u.updatesDir()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		rel, err := client.Latest(ctx)
		ready := ""
		if err == nil && dir != "" && canary.Newer(current, rel.Version) {
			candidate := filepath.Join(dir, rel.APKName)
			if verr := canary.VerifyFile(candidate, rel.Digest); verr == nil {
				ready = candidate
			} else if errors.Is(verr, canary.ErrChecksumMismatch) {
				// A damaged copy is no use; drop it so the download replaces it.
				_ = os.Remove(candidate)
			}
		}
		c.Post(func() {
			u.checking = false
			if err != nil {
				u.failure.Set(updateCheckFailed)
				u.phase.Set(updateFailed)
				return
			}
			u.release = rel
			u.latestVersion.Set(rel.Version)
			if !canary.Newer(current, rel.Version) {
				u.phase.Set(updateUpToDate)
				return
			}
			if ready != "" {
				// The APK is already here and passed its SHA-256 check:
				// offer install, not another download.
				u.apkPath = ready
				u.progress.Set(1)
				u.phase.Set(updateReady)
				return
			}
			u.phase.Set(updateAvailable)
		})
	}()
}

// download fetches the release APK into the cache, checks its SHA-256 and
// reports progress. The section's button offers install once it is ready.
func (u *updater) download(c *ui.Context) {
	if u == nil || u.client == nil || u.downloading || u.release.Version == "" {
		return
	}
	dir, err := u.updatesDir()
	if err != nil {
		u.failure.Set(updateDownloadFailed)
		u.phase.Set(updateFailed)
		return
	}
	u.downloading = true
	u.apkPath = ""
	u.failure.Set(updateNoFailure)
	u.progress.Set(0)
	u.phase.Set(updateDownloading)
	client := u.client
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		var (
			rel  canary.Release
			dest string
			err  error
		)
		for attempt := 0; attempt < 2; attempt++ {
			latest, lerr := client.Latest(ctx)
			if lerr != nil {
				err = lerr
				break
			}
			if attempt > 0 &&
				latest.Version == rel.Version &&
				latest.APKName == rel.APKName &&
				latest.Digest == rel.Digest {
				// The release did not change; keep the first failure and
				// let the user retry instead of looping on the same URL.
				break
			}
			rel = latest
			dest = filepath.Join(dir, rel.APKName)
			attemptRel := rel
			c.Post(func() {
				if !u.downloading {
					return
				}
				u.release = attemptRel
				u.latestVersion.Set(attemptRel.Version)
				u.progress.Set(0)
			})
			if err = os.MkdirAll(dir, 0o755); err != nil {
				break
			}
			// A new download starts from an empty update directory: an APK
			// left from an earlier attempt and any partial file go before
			// the current release is fetched.
			if err = clearUpdatesDir(dir); err != nil {
				break
			}
			lastPercent := -1
			progress := func(done, total int64) {
				ratio := float32(0)
				if total > 0 {
					ratio = float32(done) / float32(total)
				}
				percent := int(ratio * 100)
				if percent == lastPercent {
					return
				}
				lastPercent = percent
				c.Post(func() {
					if u.downloading {
						u.progress.Set(ratio)
					}
				})
			}
			err = client.Download(ctx, rel, dest, progress)
			if err == nil || ctx.Err() != nil {
				break
			}
		}
		c.Post(func() { u.finishDownload(err, dest) })
	}()
}

func (u *updater) finishDownload(err error, dest string) {
	u.downloading = false
	if err != nil {
		if errors.Is(err, canary.ErrChecksumMismatch) {
			u.failure.Set(updateChecksumFailed)
		} else {
			u.failure.Set(updateDownloadFailed)
		}
		u.phase.Set(updateFailed)
		return
	}
	u.apkPath = dest
	u.progress.Set(1)
	u.failure.Set(updateNoFailure)
	u.phase.Set(updateReady)
}

// clearUpdatesDir removes the files of the updater's private directory.
func clearUpdatesDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// cleanupCache drops downloaded APKs that this running build has already
// installed or has outgrown, along with partial files, when the app starts.
// A canary APK newer than the running build stays for the next install.
func (u *updater) cleanupCache() {
	if u == nil {
		return
	}
	dir, err := u.updatesDir()
	if err != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		version, ok := canary.VersionFromAPKName(name)
		if ok && canary.Newer(u.currentVersion, version) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

// install opens the system menu that allows this app to install unknown
// apps, or the system installer for the downloaded APK when that is
// already allowed. It stays usable while the reader comes back from the
// settings page: the next tap sees the granted permission and installs.
func (u *updater) install(c *ui.Context) {
	if u == nil || u.installer == nil || u.apkPath == "" || u.downloading {
		return
	}
	if _, err := os.Stat(u.apkPath); err != nil {
		// The cached APK went away; go back to offering a download.
		u.apkPath = ""
		if u.release.Version != "" {
			u.phase.Set(updateAvailable)
		} else {
			u.phase.Set(updateIdle)
		}
		return
	}
	allowed, err := u.installer.CanInstall()
	if err != nil {
		u.failure.Set(updateInstallFailed)
		u.phase.Set(updateFailed)
		return
	}
	if !allowed {
		if err := u.installer.OpenInstallSettings(); err != nil {
			u.failure.Set(updateInstallFailed)
			u.phase.Set(updateFailed)
			return
		}
		u.failure.Set(updateNoFailure)
		u.phase.Set(updateNeedsPermission)
		return
	}
	if err := u.installer.Install(u.apkPath); err != nil {
		u.failure.Set(updateInstallFailed)
		u.phase.Set(updateFailed)
		return
	}
	u.failure.Set(updateNoFailure)
	u.phase.Set(updateInstalling)
}

func (u *updater) updatesDir() (string, error) {
	if u.updateDir != "" {
		return u.updateDir, nil
	}
	base, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "updates"), nil
}
