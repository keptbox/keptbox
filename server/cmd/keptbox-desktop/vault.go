package main

import (
	"context"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// joining is how long opening the vault may take: its password is made slow to guess, and a small computer needs a while for it.
const joining = 2 * time.Minute

// vaultAsk is the question for the vault's password on the page where a folder is added. The password is asked this once and not kept.
func vaultAsk(password *widget.Entry) fyne.CanvasObject {
	return card(cPage, cLine, 14, column(10, field(T("Vault password"), password),
		words(T("It is asked only now and is not kept. Without it or the recovery key, nobody can open these copies."), cMuted, 13)))
}

// vaultPlaceSays is where in the vault a folder goes, as its card shows it.
func vaultPlaceSays(p desktop.Pair) string {
	return T("Vault") + " / " + strings.ReplaceAll(p.RemotePath, "/", " / ")
}

// vaultAgain asks for the vault's password once more, when a folder cannot go into it without.
func (u *ui) vaultAgain(why string) {
	password := widget.NewPasswordEntry()
	wrong := newTrouble("")
	var d *dialog.CustomDialog
	var go_ *widget.Button
	go_ = widget.NewButtonWithIcon(T("Go on"), theme.ConfirmIcon(), func() {
		if password.Text == "" || go_.Disabled() {
			return
		}
		typed := password.Text
		go_.Disable()
		wrong.Say("")
		go func() {
			ctx, stop := context.WithTimeout(context.Background(), joining)
			defer stop()
			err := u.c.VaultAgain(ctx, typed)
			inWindow(func() {
				go_.Enable()
				if err != nil {
					wrong.Say(said(err))
					return
				}
				password.SetText("")
				d.Hide()
				u.refresh()
			})
		}()
	})
	go_.Importance = widget.HighImportance
	password.OnSubmitted = func(string) { go_.OnTapped() }
	in := column(12, words(why, cText, 14), field(T("Vault password"), password), wrong.box)
	d = dialog.NewCustomWithoutButtons(T("The vault needs its password"), container.NewVScroll(pad(0, 0, 2, 10, in)), u.w)
	d.SetButtons([]fyne.CanvasObject{widget.NewButtonWithIcon(T("Cancel"), theme.CancelIcon(), func() { password.SetText(""); d.Hide() }), go_})
	d.Resize(fyne.NewSize(460, 280))
	d.Show()
	u.w.Canvas().Focus(password)
}

// keepInVault adds a folder that goes into the vault.
func (u *ui) keepInVault(local, password string, what desktop.Choice) error {
	ctx, stop := context.WithTimeout(context.Background(), joining)
	defer stop()
	return u.c.KeepInVault(ctx, local, password, what)
}
