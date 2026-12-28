package backup

import (
	"bufio"
	"context"
	"encoding/hex"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// What the files of a plain copy hold, by their hashes. A file's size and date do not tell: an encrypted container keeps both whatever is
// put in it, and a program that edits a photo's facts can put the date back. The list lies beside the files as lines of a hash and a quoted
// path, the last one of a path counts, and a copy without one, or with one that cannot be read, is read itself.
const (
	mirrorSums     = ".keptbox-sums"
	mirrorSumsPart = ".keptbox-sums-part" // the list being written anew
)

// mirrorReading is how long one run reads files of a copy that nothing is known of. A copy from before 0.10.6 can be a whole disk, and
// the backup of the night should not take the day; the next run goes on. What is known to have changed does not wait for it.
var mirrorReading = 10 * time.Minute

type sums struct {
	root  *os.Root
	of    map[string]string
	lines int
	out   *os.File
}

func readSums(root *os.Root) *sums {
	s := &sums{root: root, of: map[string]string{}}
	if fi, err := root.Lstat(mirrorSums); err != nil || !fi.Mode().IsRegular() {
		return s
	}
	f, err := root.Open(mirrorSums)
	if err != nil {
		return s
	}
	defer f.Close()
	in := bufio.NewScanner(f)
	in.Buffer(nil, 64<<10) // the longest path there can be, quoted
	for in.Scan() {
		s.lines++
		sum, quoted, _ := strings.Cut(in.Text(), " ")
		if p, err := strconv.Unquote(quoted); err == nil && sum != "" {
			s.of[p] = sum
		}
	}
	return s
}

// put notes what a file of the copy holds.
func (s *sums) put(p, sum string) error {
	if s.out == nil {
		if fi, err := s.root.Lstat(mirrorSums); err == nil && !fi.Mode().IsRegular() {
			if err := s.root.Remove(mirrorSums); err != nil { // the link, not what it leads to, and no folder with something in it
				s.of[p] = sum
				return nil // it goes on without a list, and reads the files each time
			}
		}
		f, err := s.root.OpenFile(mirrorSums, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
		if err != nil {
			return err
		}
		s.out = f
		if _, err := f.WriteString("\n"); err != nil { // the last line may have been cut off
			return err
		}
	}
	s.of[p] = sum
	s.lines++
	_, err := s.out.WriteString(sum + " " + strconv.Quote(p) + "\n")
	return err
}

// close ends the list, and writes it anew once it is mostly lines that no longer count.
func (s *sums) close(wanted map[string]bool) error {
	if s.out != nil {
		if err := s.out.Close(); err != nil {
			return err
		}
		s.out = nil
	}
	if fi, err := s.root.Lstat(mirrorSums); wanted == nil || s.lines <= 2*len(wanted)+1000 || err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	f, err := s.root.OpenFile(mirrorSumsPart, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	out := bufio.NewWriter(f)
	for p, sum := range s.of {
		if wanted[p] {
			out.WriteString(sum + " " + strconv.Quote(p) + "\n") // Flush says whether it went well
		}
	}
	err = out.Flush()
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.root.Rename(mirrorSumsPart, mirrorSums)
	}
	if err != nil {
		s.root.Remove(mirrorSumsPart)
	}
	return err
}

// sumOf reads a file of the copy.
func sumOf(ctx context.Context, root *os.Root, target string, h hash.Hash) (string, error) {
	f, err := root.Open(filepath.Clean(target))
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}
