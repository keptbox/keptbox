// Package disks knows what a folder is stored on, because a home server is often a small system
// disk or memory card with a big disk beside it (ADR 0025).
package disks

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Mount is one line of the kernel's list of mounted file systems.
type Mount struct {
	Point, Type, Source string
	Which               string // its number, device and the folder of it that is shown: another when something else is mounted there
}

// parseMountinfo reads the format of /proc/self/mountinfo:
//
//	36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3 /dev/root rw,errors=continue
func parseMountinfo(r io.Reader) []Mount {
	var out []Mount
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		left, right, ok := strings.Cut(s.Text(), " - ")
		if !ok {
			continue
		}
		a, b := strings.Fields(left), strings.Fields(right)
		if len(a) < 5 || len(b) < 2 {
			continue
		}
		out = append(out, Mount{Point: unescape(a[4]), Type: b[0], Source: unescape(b[1]), Which: a[0] + " " + a[2] + " " + a[3]})
	}
	return out
}

// unescape undoes the kernel's octal escapes: a space in a path arrives as \040.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// mounted is a variable so tests can describe any machine.
var mounted = func() []Mount {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil // not Linux: nothing is known, and nothing is claimed
	}
	defer f.Close()
	return parseMountinfo(f)
}

// mountOf finds what holds path: the longest mount point above it, the last one mounted if several
// share a place. Keeping to the folder that exists matters for a target yet to be created.
func mountOf(all []Mount, path string) (Mount, bool) {
	var best Mount
	found := false
	for _, m := range all {
		if (m.Point == "/" || path == m.Point || strings.HasPrefix(path, m.Point+"/")) && (!found || len(m.Point) >= len(best.Point)) {
			best, found = m, true
		}
	}
	return best, found
}

// Report is what a file system means for keeping data on it.
type Report struct {
	Type     string
	Problems []string // reasons not to choose it
	Warnings []string // it works, but people should know
}

const (
	noOwners  = "this file system has no owners or permissions: anyone who can sign in to this machine can read the files"
	noJournal = "exFAT keeps no journal, so a power cut or pulling the disk out can damage it; NTFS or ext4 is safer"
	netNote   = "this is a network or shared folder, and the database cannot rely on its locks there, so it could be damaged; use a disk on this machine"
	fuseNote  = "this file system runs through FUSE, which is slower, and the database needs a disk it can trust; ext4 is safer"
)

// Check looks at the disk holding dir. It says nothing about file systems it does not know: on
// those the database's own test decides.
func Check(dir string) Report {
	m, ok := mountOf(mounted(), dir)
	if !ok {
		return Report{}
	}
	r := Report{Type: m.Type}
	switch t := m.Type; {
	case t == "vfat" || t == "msdos" || t == "fuse.fusefat":
		r.Problems = append(r.Problems, "FAT32 cannot hold a file over 4 GB, so videos and backups would fail; format the disk as ext4, NTFS or exFAT")
	case slices.Contains(network, t):
		r.Problems = append(r.Problems, netNote)
	case t == "exfat" || t == "fuse.exfat":
		r.Warnings = append(r.Warnings, noOwners, noJournal)
	case t == "ntfs" || t == "ntfs3" || t == "fuseblk":
		r.Warnings = append(r.Warnings, noOwners)
	case strings.HasPrefix(t, "fuse."):
		r.Warnings = append(r.Warnings, fuseNote)
	}
	return r
}

// OfFiles is what it means for the files alone, with the database on another disk (ADR 0139).
func (r Report) OfFiles() Report {
	aboutDatabase := func(note string) bool { return note == netNote || note == fuseNote }
	return Report{Type: r.Type, Problems: slices.DeleteFunc(slices.Clone(r.Problems), aboutDatabase), Warnings: slices.DeleteFunc(slices.Clone(r.Warnings), aboutDatabase)}
}

var network = []string{"nfs", "nfs4", "cifs", "smb3", "smbfs", "9p", "drvfs", "ceph", "glusterfs", "afs", "lustre", "fuse.sshfs", "fuse.rclone", "fuse.s3fs", "fuse.gcsfuse"}

// reports are the file systems of this machine's own disks: whoever changes something on them does it through
// this kernel, which then says so. On a network share, a pool that shows other folders (mergerfs) or a container's
// own layers something can change without a word.
var reports = []string{"ext2", "ext3", "ext4", "xfs", "btrfs", "zfs", "f2fs", "bcachefs", "jfs", "reiserfs", "tmpfs",
	"ntfs", "ntfs3", "fuseblk", "vfat", "msdos", "exfat", "hfs", "hfsplus"}

// pools show the folders of several disks of this machine as one (Unraid's /mnt/user, mergerfs). What is changed through the pool this kernel
// tells; what a program changes on one of its disks, past the pool, nobody does.
var pools = []string{"fuse.shfs", "shfs", "fuse.mergerfs", "mergerfs", "fuse.unionfs", "fuse.unionfs-fuse", "fuse.mhddfs", "aufs"}

// Mounts is what is mounted at one moment.
type Mounts []Mount

// Now reads it, without touching any disk. Off Linux it is empty.
func Now() Mounts { return mounted() }

// At is what holds dir.
func (all Mounts) At(dir string) (Mount, bool) { return mountOf(all, dir) }

// Under says what holds dir and what is mounted below it, as a text that changes when that does, and whether all
// of it tells of its changes. It is "" when nothing is known, and waits is true for a place that is mounted only when
// somebody goes there.
func (all Mounts) Under(dir string) (key string, tells, waits bool) {
	here, ok := mountOf(all, dir)
	if !ok {
		return "", false, false
	}
	tells = slices.Contains(reports, here.Type)
	key = here.Point + " " + here.Type + " " + here.Source + " " + here.Which
	for _, m := range all {
		if dir == "/" || strings.HasPrefix(m.Point, dir+"/") {
			key += "\n" + m.Point + " " + m.Type + " " + m.Source + " " + m.Which
			tells = tells && slices.Contains(reports, m.Type)
		}
	}
	return key, tells, here.Type == "autofs"
}

// Pool says whether dir itself is on a pool of this machine's disks.
func (all Mounts) Pool(dir string) bool {
	here, ok := mountOf(all, dir)
	return ok && slices.Contains(pools, here.Type)
}

// Pooled says whether dir is on a pool of this machine's disks, or has one below it, and on nothing else that does not tell of its changes.
func (all Mounts) Pooled(dir string) bool {
	here, ok := mountOf(all, dir)
	if !ok {
		return false
	}
	pooled := false
	for _, m := range append(Mounts{here}, all...) {
		if m != here && dir != "/" && !strings.HasPrefix(m.Point, dir+"/") {
			continue
		}
		if slices.Contains(pools, m.Type) {
			pooled = true
		} else if !slices.Contains(reports, m.Type) {
			return false
		}
	}
	return pooled
}

// Place is a disk that can hold the data.
type Place struct {
	Path        string `json:"path"`
	Type        string `json:"type"`
	TotalBytes  int64  `json:"total_bytes"`
	FreeBytes   int64  `json:"free_bytes"`
	Card        bool   `json:"card"` // a memory card: small, and it wears out
	Current     bool   `json:"current"`
	Writable    bool   `json:"writable"`
	Recommended bool   `json:"recommended"`
}

var (
	usable = []string{"ext4", "ext3", "xfs", "btrfs", "f2fs", "zfs", "ntfs", "ntfs3", "exfat", "fuseblk"}
	system = []string{"/boot", "/efi", "/usr", "/var", "/nix", "/snap", "/proc", "/sys", "/dev", "/tmp", "/etc", "/opt", "/bin", "/sbin", "/lib"}
)

func isSystem(point string) bool {
	if point == "/" || point == "/run" || (strings.HasPrefix(point, "/run/") && !strings.HasPrefix(point, "/run/media/")) {
		return true
	}
	return slices.ContainsFunc(system, func(p string) bool { return point == p || strings.HasPrefix(point, p+"/") })
}

// List gives the disks the data could live on, the one it is on first. One entry means there is
// nothing to choose.
func List(current string) []Place {
	all := mounted()
	here, known := mountOf(all, current)
	free, total, _ := room(nearest(current))
	out := []Place{{Path: current, Type: here.Type, FreeBytes: free, TotalBytes: total, Card: isCard(here.Source), Current: true, Writable: canWrite(nearest(current))}}
	if !known {
		return out
	}
	seen := map[string]bool{here.Source: true}
	sorted := slices.Clone(all)
	slices.SortStableFunc(sorted, func(a, b Mount) int { return len(a.Point) - len(b.Point) }) // bind mounts of a disk come after it
	for _, m := range sorted {
		if seen[m.Source] || !slices.Contains(usable, m.Type) || isSystem(m.Point) || (m.Type != "zfs" && !strings.HasPrefix(m.Source, "/dev/")) {
			continue
		}
		if !isFolder(m.Point) {
			continue // Docker mounts single files too
		}
		free, total, ok := room(m.Point)
		if !ok {
			continue
		}
		seen[m.Source] = true
		out = append(out, Place{Path: m.Point, Type: m.Type, FreeBytes: free, TotalBytes: total, Card: isCard(m.Source), Writable: canWrite(m.Point)})
	}
	recommend(out)
	return out
}

// These are variables so tests can describe any machine.
var (
	room     = space
	isFolder = func(path string) bool {
		st, err := os.Stat(path)
		return err == nil && st.IsDir()
	}
)

func isCard(source string) bool { return strings.Contains(source, "mmcblk") }

// recommend picks the writable disk with the most room. The current one has to lose clearly:
// nobody should be sent to another disk for a few percent.
func recommend(places []Place) {
	best := 0
	for i, p := range places {
		if p.Writable && float64(p.FreeBytes) > float64(places[best].FreeBytes)*1.2 {
			best = i
		}
	}
	places[best].Recommended = true
}

// Folder is where the data goes on a disk that was chosen.
func Folder(p Place) string {
	if p.Current {
		return p.Path
	}
	return filepath.Join(p.Path, "keptbox")
}

// nearest is the closest folder that exists: what is asked about may yet have to be created.
func nearest(path string) string {
	for {
		if _, err := os.Stat(path); err == nil {
			return path
		}
		parent := filepath.Dir(path)
		if parent == path {
			return path
		}
		path = parent
	}
}

// Space says how much room there is where path would go.
func Space(path string) (free, total int64, ok bool) { return space(nearest(path)) }

// CanWrite reports whether the server may make something in this folder, without trying.
func CanWrite(path string) bool { return canWrite(path) }
