//go:build !(linux || freebsd || openbsd || netbsd)

package desktop

// AppID is the program's name to the system.
const AppID = "app.keptbox.desktop"

// PutMenuEntry does nothing here: the program itself carries its icon.
func PutMenuEntry(string, []byte) error { return nil }
