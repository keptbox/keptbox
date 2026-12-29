package desktop_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The settings are written beside the old ones first: a folder in the way of that stands for a full disk or a folder that may not be
// written to. What is said to have failed must not have happened by half.

func TestAFolderStaysWhenItsRemovalCannotBeSaved(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "desktop.json")
	pair := desktop.Pair{Local: filepath.Join(dir, "photos"), RemoteID: "remote-1", RemotePath: "Photos"}
	settings, err := json.Marshal(desktop.Settings{Server: "https://box.test", Folders: []desktop.Pair{pair}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, settings, 0o600); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "state-remote-1.json")
	if err := os.WriteFile(statePath, []byte(`{"base":{"a.jpg":{"node":"node-1"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(settingsPath+".new", 0o700); err != nil {
		t.Fatal(err)
	}

	c, err := desktop.Open(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Forget(pair.RemoteID); err == nil {
		t.Fatal("Forget unexpectedly saved settings")
	}

	reopened, err := desktop.Open(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	_, stateErr := os.Stat(statePath)
	if len(reopened.Settings().Folders) != 1 || stateErr != nil {
		t.Fatalf("on disk %d folders, its state: %v", len(reopened.Settings().Folders), stateErr)
	}
	if n := len(c.Settings().Folders); n != 1 {
		t.Fatalf("%d folders in the window, but the removal was said to have failed", n)
	}
	// Once it can be saved, the folder goes, and nothing of its state is left for when it is added again.
	if err := os.Remove(settingsPath + ".new"); err != nil {
		t.Fatal(err)
	}
	if err := c.Forget(pair.RemoteID); err != nil {
		t.Fatal(err)
	}
	left, err := filepath.Glob(filepath.Join(dir, "state-*"))
	if err != nil || len(left) != 0 || len(c.Settings().Folders) != 0 {
		t.Fatal(left, err, c.Settings().Folders)
	}
}

func TestAFolderThatCannotBeSavedIsNotKept(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "desktop.json")
	c, err := desktop.Open(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(dir, "photos")
	if err := os.Mkdir(local, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(settingsPath+".new", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := c.Keep(desktop.Pair{Local: local, RemoteID: w.synced.ID, RemotePath: "Laptop"}, nil, desktop.Choice{}); err == nil {
		t.Fatal("Keep unexpectedly saved settings")
	}
	if got := len(c.Settings().Folders); got != 0 {
		t.Fatalf("failed addition remained active in memory: %d kept folders", got)
	}
}
