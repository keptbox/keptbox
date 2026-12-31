package drive

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/keptbox/keptbox/server/internal/disks"
)

// Disks the server sees, to attach or to back up to (K1040, ADR 0054): the mount points below the allowed
// roots, each a disk of its own. What only the system has (proc, tmpfs and the like) is left out. Off
// Linux, or without /proc, there are none and folders are chosen as before.

// notDisks are the kinds of mount that hold no disk a person would back up to.
var notDisks = []string{"proc", "sysfs", "tmpfs", "devtmpfs", "devpts", "cgroup", "cgroup2", "securityfs", "debugfs", "tracefs", "configfs",
	"fusectl", "mqueue", "hugetlbfs", "pstore", "bpf", "autofs", "binfmt_misc", "overlay", "squashfs", "nsfs", "ramfs", "rpc_pipefs", "efivarfs", "fuse.lxcfs", "fuse.portal"}

type mount struct{ path, kind string }

// mountsIn reads /proc/self/mountinfo's lines: the fifth field is where it is mounted, the kind follows " - ".
func mountsIn(info string) []mount {
	var out []mount
	for _, line := range strings.Split(info, "\n") {
		fields := strings.Fields(line)
		dash := slices.Index(fields, "-")
		if len(fields) < 5 || dash < 0 || dash+1 >= len(fields) {
			continue
		}
		out = append(out, mount{path: unescapeMount(fields[4]), kind: fields[dash+1]})
	}
	return out
}

// unescapeMount undoes the kernel's octal escapes for spaces, tabs, newlines and backslashes.
func unescapeMount(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}

// startPlaces is where choosing starts: the main disk (the home folder there), the other disks the
// server sees below the allowed roots, then the roots that hold something else (ADR 0054).
func (d *Drive) startPlaces(mounts []mount) []Place {
	out := []Place{}
	if d.home != "" && !inside(d.home, d.realDataDir()) {
		p := d.place(d.home, filepath.Base(d.home))
		p.Kind = PlaceMain
		out = append(out, p)
	}
	found := d.disksIn(mounts)
	out = append(out, found...)
	for _, root := range d.placeRoots() {
		if d.holdsMore(root, found) {
			out = append(out, d.place(root, root))
		}
	}
	return out
}

// disksIn are the mounts below the allowed roots. The one with KeptBox's data is there too, and says
// so: it cannot be chosen whole, but a folder on it can.
func (d *Drive) disksIn(mounts []mount) []Place {
	out := []Place{}
	seen := map[string]bool{}
	for _, m := range mounts {
		if slices.Contains(notDisks, m.kind) {
			continue
		}
		real, err := filepath.EvalSymlinks(m.path)
		if err != nil || seen[real] || !d.belowRoot(real) || inside(real, d.realDataDir()) {
			continue
		}
		if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
			continue
		}
		seen[real] = true
		p := d.place(real, filepath.Base(real))
		p.Kind, p.Data = PlaceDisk, slices.ContainsFunc(d.ownFolders(), func(own string) bool { return inside(own, real) })
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Place) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// holdsMore reports whether a root is worth showing beside the disks found: not an empty /media, nor a
// /mnt with nothing but those disks in it.
func (d *Drive) holdsMore(root string, found []Place) bool {
	if slices.ContainsFunc(found, func(p Place) bool { return p.Path == root }) {
		return false
	}
	if disks.CanWrite(root) {
		return true
	}
	in, err := d.BrowsePlaces(root)
	return err == nil && slices.ContainsFunc(in, func(f Place) bool {
		return !slices.ContainsFunc(found, func(p Place) bool { return inside(p.Path, f.Path) })
	})
}
