//go:build windows

package winfs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func value(t *testing.T, key, name string) string {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	if s, _, err := k.GetStringValue(name); err == nil {
		return s
	}
	return ""
}

// A folder among the Explorer's places is a class of the person's own that names it, listed in the two places the Explorer reads.
func TestAFolderAmongTheExplorersPlaces(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "Kept Böx"), filepath.Join(t.TempDir(), "Tez")
	t.Cleanup(func() { LeavePlaces() })
	for range 2 { // again changes nothing
		if err := PutPlace(a, "KeptBox", `C:\Kept\KeptBox.exe`); err != nil {
			t.Fatal(err)
		}
	}
	if err := PutPlace(b, "KeptBox – Tez", `C:\Kept\KeptBox.exe`); err != nil {
		t.Fatal(err)
	}
	id := placeID(a)
	if id == placeID(b) || len(id) != 38 {
		t.Fatal(id, placeID(b))
	}
	class := `Software\Classes\CLSID\` + id
	if got := value(t, class+`\Instance\InitPropertyBag`, "TargetFolderPath"); got != a {
		t.Fatalf("it leads to %q", got)
	}
	if got := value(t, class, ""); got != "KeptBox" {
		t.Fatalf("its name is %q", got)
	}
	if got := value(t, class+`\DefaultIcon`, ""); got != `C:\Kept\KeptBox.exe,0` {
		t.Fatalf("its icon is %q", got)
	}
	for _, list := range placeLists {
		if value(t, list+`\`+id, "") != "KeptBox" {
			t.Fatal("not in ", list)
		}
	}
	if err := TakePlace(a); err != nil {
		t.Fatal(err)
	}
	if err := TakePlace(a); err != nil {
		t.Fatal("one that is not there: ", err)
	}
	gone := func(folder string) {
		t.Helper()
		for _, key := range append([]string{`Software\Classes\CLSID`}, placeLists...) {
			if k, err := registry.OpenKey(registry.CURRENT_USER, key+`\`+placeID(folder), registry.QUERY_VALUE); err == nil {
				k.Close()
				t.Fatal("still in ", key)
			}
		}
	}
	gone(a)
	if value(t, placeLists[0]+`\`+placeID(b), "") == "" {
		t.Fatal("the other one went too")
	}
	if err := LeavePlaces(); err != nil { // the uninstaller, which knows no folders
		t.Fatal(err)
	}
	gone(b)
}

// Only the person's own programs ask on the pipe, several at once, and it ends when the program does.
func TestThePipeAnswers(t *testing.T) {
	name, err := PipeName()
	if err != nil {
		t.Fatal(err)
	}
	name += "-try"
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() {
		ended <- Answer(ctx, name, func(p string) string {
			if p == "none" {
				return ""
			}
			return "kept " + p
		})
	}()
	ask := func(path string) (string, error) {
		var h windows.Handle
		at, _ := windows.UTF16PtrFromString(name)
		for i := 0; ; i++ {
			if h, err = windows.CreateFile(at, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0); err == nil {
				break
			}
			if i == 300 {
				return "", err
			}
			time.Sleep(10 * time.Millisecond)
		}
		defer windows.CloseHandle(h)
		var n uint32
		if err := windows.WriteFile(h, []byte(path), &n, nil); err != nil {
			return "", err
		}
		b := make([]byte, 200)
		err := windows.ReadFile(h, b, &n, nil)
		return string(b[:n]), err
	}
	var all sync.WaitGroup
	for i := range 12 {
		all.Go(func() {
			p := fmt.Sprintf(`C:\Kept\ağaç %d.txt`, i)
			for range 10 {
				if got, err := ask(p); err != nil || got != "kept "+p {
					t.Errorf("%q %v", got, err)
				}
			}
		})
	}
	all.Wait()
	if got, err := ask("none"); err == nil || got != "" {
		t.Fatalf("nothing to say, and it said %q", got)
	}
	if err := Answer(ctx, name, nil); err == nil {
		t.Fatal("a second one answers on the same pipe")
	}
	stop()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it does not end")
	}
}

func TestTheSignsArePutInPlaceAndTakenAway(t *testing.T) {
	if !wine() {
		t.Skip("it needs an administrator, and changes the computer")
	}
	if SignsThere() {
		t.Fatal("there before")
	}
	t.Cleanup(func() { TakeSigns() })
	dir, _ := signsFolder()
	files := func() (names []string) {
		in, _ := os.ReadDir(dir)
		for _, f := range in {
			names = append(names, f.Name())
		}
		return names
	}
	for i, dll := range []string{"one", "one", "two"} { // again, and a newer one in its place
		if err := PutSigns([]byte(dll)); err != nil || !SignsThere() {
			t.Fatal(err, SignsThere())
		}
		if n := files(); len(n) != 1 {
			t.Fatalf("%d: %v", i, n)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, files()[0])); string(b) != dll {
			t.Fatalf("%q", b)
		}
	}
	os.Remove(filepath.Join(dir, files()[0]))
	if SignsThere() {
		t.Fatal("there without its file")
	}
	if err := TakeSigns(); err != nil || SignsThere() {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("its folder stayed")
	}
	if err := TakeSigns(); err != nil {
		t.Fatal("nothing to take: ", err)
	}
}

func TestTheFoldersToAskAbout(t *testing.T) {
	folders := func() []string {
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\KeptBox`, registry.QUERY_VALUE)
		if err != nil {
			return nil
		}
		defer k.Close()
		s, _, _ := k.GetStringsValue("Folders")
		return s
	}
	want := []string{`C:\Users\ada\KeptBox`, `D:\Tez`}
	if err := MarkFolders(want); err != nil || !slices.Equal(folders(), want) {
		t.Fatal(err, folders())
	}
	for range 2 {
		if err := MarkFolders(nil); err != nil || len(folders()) != 0 {
			t.Fatal(err, folders())
		}
	}
}
