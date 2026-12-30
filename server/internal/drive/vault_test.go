package drive_test

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Finding 1: ordinary operations (copy, extract, rename, move, restore) must never place a regular
// folder into the vault folder's reserved slot at the top of My files, where it would disappear,
// refuse changes, and risk being wiped when starting the vault over.
func TestVaultFolderNameReservedAtRoot(t *testing.T) {
	e := setup(t)

	// Copying a subfolder named "KeptBox Vault" (or a case variant) to the top of My files must
	// land under a numbered visible name, never taking the vault folder's slot.
	sub := e.mkdir(e.root, "Sub")
	src := e.mkdir(sub, drive.VaultFolder)
	e.upload(src, "plain.txt", "hello", "")
	copied, err := e.d.Copy(e.ctx, e.user.ID, src.ID, e.root.ID)
	if err != nil {
		t.Fatalf("copy to root: %v", err)
	}
	if copied.Name == drive.VaultFolder {
		t.Fatalf("copied folder took the vault folder name at root: %+v", copied)
	}
	if !slices.Contains(e.names(e.root), copied.Name) {
		t.Fatalf("copied folder disappeared from root listing: %v", e.names(e.root))
	}
	if isVault, err := e.d.IsVaultFolder(e.ctx, e.user.ID, copied.ID); err != nil || isVault {
		t.Fatalf("copied folder treated as vault folder: %v %v", isVault, err)
	}

	// Lowercase variant copied to root must also avoid the reserved slot.
	sub2 := e.mkdir(e.root, "Sub2")
	lower := e.mkdir(sub2, "keptbox vault")
	copiedLower, err := e.d.Copy(e.ctx, e.user.ID, lower.ID, e.root.ID)
	if err != nil {
		t.Fatalf("copy lowercase to root: %v", err)
	}
	if copiedLower.Name == "keptbox vault" || copiedLower.Name == drive.VaultFolder {
		t.Fatalf("lowercase copied folder took the vault slot: %+v", copiedLower)
	}

	// Unpacking "KeptBox Vault.zip" at the top of My files must not create "KeptBox Vault" at root.
	z := e.upload(e.root, drive.VaultFolder+".zip", makeZip(t, zipFile{name: "note.txt", body: "plain"}), "")
	extracted, err := e.d.Extract(e.ctx, e.user.ID, z.ID, e.root.ID)
	if err != nil {
		t.Fatalf("extract at root: %v", err)
	}
	if extracted.Name == drive.VaultFolder {
		t.Fatalf("extracted folder took the vault folder name at root: %+v", extracted)
	}
	if !slices.Contains(e.names(e.root), extracted.Name) {
		t.Fatalf("extracted folder disappeared from root listing: %v", e.names(e.root))
	}

	// Renaming a folder at root to "KeptBox Vault" (or case variant) must be refused.
	hand := e.mkdir(e.root, "Ordinary")
	for _, bad := range []string{drive.VaultFolder, "keptbox vault"} {
		name := bad
		if _, err := e.d.Update(e.ctx, e.user.ID, hand.ID, hand.Rev, drive.Change{Name: &name}); !errors.Is(err, drive.ErrVaultFolder) {
			t.Fatalf("rename at root to %q: got %v, want ErrVaultFolder", bad, err)
		}
	}

	// Moving a subfolder named "KeptBox Vault" into root must be refused.
	if _, err := e.d.Update(e.ctx, e.user.ID, src.ID, src.Rev, drive.Change{ParentID: &e.root.ID}); !errors.Is(err, drive.ErrVaultFolder) {
		t.Fatalf("move subfolder named %q into root: got %v, want ErrVaultFolder", drive.VaultFolder, err)
	}

	// Restoring a trashed folder named "KeptBox Vault" whose parent is gone must not take the vault slot at root.
	vanishing := e.mkdir(e.root, "Vanishing")
	trashed := e.mkdir(vanishing, drive.VaultFolder)
	if err := e.d.Trash(e.ctx, e.user.ID, trashed.ID, trashed.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, vanishing.ID, vanishing.Rev); err != nil {
		t.Fatal(err)
	}
	restored, err := e.d.Restore(e.ctx, e.user.ID, trashed.ID)
	if err != nil {
		t.Fatalf("restore to root: %v", err)
	}
	if restored.Name == drive.VaultFolder {
		t.Fatalf("restored folder took the vault folder name at root: %+v", restored)
	}
	if !slices.Contains(e.names(e.root), restored.Name) {
		t.Fatalf("restored folder disappeared from root listing: %v", e.names(e.root))
	}
}

// The sealed files of a vault that starts over go one by one, and its folder last: a file of one's own that came into it meanwhile
// is not deleted with it.
func TestAFileThatComesWhileTheVaultGoesStays(t *testing.T) {
	e := setup(t)
	e.vault()
	vault := e.mkdir(e.root, drive.VaultFolder)
	sealed := e.upload(vault, "a.kbv", "ciphertext", "")
	if err := e.d.SetVaultItem(e.ctx, e.user.ID, sealed.ID, "m", 0); err != nil {
		t.Fatal(err)
	}
	var own drive.Node
	e.d.SetBeforeVaultEnd(func() { own = e.upload(vault, "own.txt", "somebody's own", "") })
	if err := e.d.DeleteVault(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.read(own.ID); got != "somebody's own" {
		t.Errorf("own.txt: %q", got)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, sealed.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Errorf("the sealed file: %v", err)
	}
	// With nothing else in it, the folder goes too, and nothing of it stays in the trash.
	e.d.SetBeforeVaultEnd(nil)
	if err := e.d.Trash(e.ctx, e.user.ID, own.ID, own.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Purge(e.ctx, e.user.ID, own.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.d.DeleteVault(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, vault.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Errorf("the empty folder: %v", err)
	}
}

// A file put into the vault's folder from outside may not be known yet as the vault starts over. It stays where it is, with the folder.
func TestAFileFromOutsideStaysAsTheVaultGoes(t *testing.T) {
	for name, at := range map[string][]string{
		"in it":                       {"outside.txt"},
		"in a folder of it":           {"Sub", "outside.txt"},
		"in the place of one that is": {"Sub"},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			vault := e.mkdir(e.root, drive.VaultFolder)
			e.mkdir(vault, "Sub")
			if name == "in the place of one that is" {
				if err := os.Remove(e.disk(drive.VaultFolder, "Sub")); err != nil {
					t.Fatal(err)
				}
				at = []string{"outside.txt"}
			}
			p := e.disk(append([]string{drive.VaultFolder}, at...)...)
			if err := os.WriteFile(p, []byte("somebody's own"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := e.d.DeleteVault(e.ctx, e.user.ID); err != nil {
				t.Fatal(err)
			}
			if err := e.d.FinishDeleting(e.ctx); err != nil {
				t.Fatal(err)
			}
			if readFile(t, p) != "somebody's own" {
				t.Error("it is gone")
			}
			if _, err := e.d.Get(e.ctx, e.user.ID, vault.ID); err != nil {
				t.Error("its folder:", err)
			}
		})
	}
}

// vault gives the account a vault: without one no file has a sealed name.
func (e *env) vault() {
	e.t.Helper()
	if _, err := e.d.SetVaultHeader(e.ctx, e.user.ID, "header", 0); err != nil {
		e.t.Fatal(err)
	}
}
