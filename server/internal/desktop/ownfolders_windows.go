package desktop

import "golang.org/x/sys/windows"

// systemFolders asks Windows, which may have moved them (another disk, OneDrive).
func systemFolders(string) []OwnFolder {
	var all []OwnFolder
	for _, k := range []struct {
		kind string
		id   *windows.KNOWNFOLDERID
	}{{"Desktop", windows.FOLDERID_Desktop}, {"Documents", windows.FOLDERID_Documents}, {"Pictures", windows.FOLDERID_Pictures}} {
		if p, err := windows.KnownFolderPath(k.id, windows.KF_FLAG_DEFAULT); err == nil {
			all = append(all, OwnFolder{Kind: k.kind, Local: p})
		}
	}
	return all
}
