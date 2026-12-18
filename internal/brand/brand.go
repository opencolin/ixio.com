// Package brand is what names this build's app on a computer: the Mac app's
// folder and id, its login item, the command in a terminal. Ixio's are here,
// and not "magpie", so an Ixio and a Magpie on one computer never take each
// other's login item, never bring each other's window forward, and never
// share an app id. It imports nothing, so any package can read it.
package brand

const (
	// Name is what the user is told the app is called.
	Name = "Ixio"
	// Command is the executable's name, and the command a terminal runs.
	Command = "ixio"
	// App is the Mac app's folder.
	App = "Ixio.app"
	// BundleID is the Mac app's id (CFBundleIdentifier) and the label of its
	// login item. build/darwin/Info.plist says the same, and a test holds
	// the two together.
	BundleID = "com.opencolin.ixio"
)
