package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// OwnFolder is one of the folders every person has on a computer, wherever the system keeps it.
type OwnFolder struct {
	Kind  string // Desktop, Documents or Pictures
	Local string
	// By is the program that keeps it on a server of its own already (OneDrive). Two at the same files undo each other's work.
	By   string
	Kept bool // it is in a kept folder, or one is in it
}

// OwnFolders are the person's Desktop, Documents and Pictures, those that are there.
func (c *Client) OwnFolders() []OwnFolder {
	home, _ := os.UserHomeDir()
	return ownAmong(systemFolders(home), home, os.Getenv, c.Settings().Folders)
}

func ownAmong(all []OwnFolder, home string, env func(string) string, kept []Pair) []OwnFolder {
	home, _ = canonical(home)
	var out []OwnFolder
	seen := map[string]bool{}
	for _, f := range all {
		fi, err := os.Stat(f.Local)
		if err != nil || !fi.IsDir() {
			continue
		}
		at, err := canonical(f.Local)
		if err != nil || within(home, at) || seen[at] {
			continue // Linux: one that is turned off is said to be the whole home folder
		}
		seen[at] = true
		for _, v := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
			if dir := env(v); dir != "" {
				if dir, err := canonical(dir); err == nil && within(at, dir) {
					f.By = "OneDrive"
				}
			}
		}
		for _, p := range kept {
			if l, err := canonical(p.Local); err == nil && (within(at, l) || within(l, at)) {
				f.Kept = true
			}
		}
		out = append(out, f)
	}
	return out
}

// homeFolders are where macOS has them, and Linux when it does not say.
func homeFolders(home string) []OwnFolder {
	var all []OwnFolder
	for _, k := range []string{"Desktop", "Documents", "Pictures"} {
		all = append(all, OwnFolder{Kind: k, Local: filepath.Join(home, k)})
	}
	return all
}

// KeepOwn keeps these folders on the server, each in one of its own name in the folder name at parent. path says where that is,
// for the person, way whether they go both ways, and what which of their files. Both ways, what is on the server already comes here too: it is the same
// computer, set up again.
func (c *Client) KeepOwn(ctx context.Context, own []OwnFolder, parent, path, name, way string, what Choice) error {
	r := c.Remote()
	if r == nil {
		return errors.New("not signed in")
	}
	top, err := r.Mkdir(ctx, parent, name)
	if err != nil {
		return err
	}
	for _, f := range own {
		n, err := r.Mkdir(ctx, top.ID, filepath.Base(f.Local))
		if err != nil {
			return err
		}
		if err := c.Keep(Pair{Local: f.Local, RemoteID: n.ID, RemotePath: path + " / " + top.Name + " / " + n.Name, Way: way}, nil, what); err != nil {
			return err
		}
	}
	return nil
}

// OwnThere says which of these are on the server already with something in them, from this computer before or from another.
func (c *Client) OwnThere(ctx context.Context, own []OwnFolder, parent, name string) ([]string, error) {
	r := c.Remote()
	if r == nil {
		return nil, errors.New("not signed in")
	}
	in := func(id, name string) (string, error) {
		all, err := r.Children(ctx, id)
		if err != nil {
			return "", err
		}
		for _, n := range all {
			if n.IsDir() && n.Name == name {
				return n.ID, nil
			}
		}
		return "", nil
	}
	top, err := in(parent, name)
	if err != nil || top == "" {
		return nil, err
	}
	var there []string
	for _, f := range own {
		id, err := in(top, filepath.Base(f.Local))
		if err != nil {
			return nil, err
		}
		if id == "" {
			continue
		}
		has, err := r.Children(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(has) > 0 {
			there = append(there, filepath.Base(f.Local))
		}
	}
	return there, nil
}

// libraries says whether a folder of macOS's is a program's own database that looks like one file: Photos, Music and TV write in
// theirs all the time, and one brought back from half a copy is broken. They are not kept.
var libraries = runtime.GOOS == "darwin"
