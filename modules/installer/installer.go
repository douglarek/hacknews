// Package installer is a native module for Android's package installer: it
// checks whether this app may install apps, opens the system screen that
// grants that permission, streams a downloaded APK into a PackageInstaller
// session, and reports how the install finished.
package installer

import "io"

// Installer checks and asks for the permission to install apps from this
// app, and installs a downloaded APK through a PackageInstaller session.
//
//mygo:native
//mygo:mainthread
type Installer interface {
	// CanInstall reports whether the user has allowed this app to install
	// unknown apps.
	CanInstall() (bool, error)
	// OpenInstallSettings opens the system settings page where the user
	// allows this app to install unknown apps.
	OpenInstallSettings() error
	// Install streams the APK at path into a fresh PackageInstaller session
	// and commits it. This app's package is updated only after the user
	// confirms the system prompt; the implementation handles that prompt
	// from the install-status broadcast. The path must be in the app's
	// files or cache directory.
	Install(path string) error
	// OnInstallStatus calls f when an install session reaches a final
	// result. Success clears the APK; a failure carries the system's
	// message. Closing the subscription stops the callbacks.
	OnInstallStatus(f func(ok bool, message string)) io.Closer
}
