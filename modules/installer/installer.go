// Package installer is a native module for Android's package installer: it
// checks whether this app may install apps, opens the system screen that
// grants that permission, and hands a downloaded APK to the system installer.
package installer

// Installer checks and asks for the permission to install apps from this
// app, and opens the system installer for a downloaded APK.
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
	// Install opens the system package installer for the APK at path. The
	// path must be inside a directory MyGo shares with other apps (the app's
	// files or cache directory).
	Install(path string) error
}
