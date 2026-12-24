package main

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/winfs"
)

// File Explorer (ADR 0091): signs on the files, from a small part Windows loads into it, and the kept folders among its places.

func sidebar() (desktop.Sidebar, bool) {
	return desktop.Sidebar{
		Put: func(f string) error {
			program, err := desktop.Program()
			if err != nil {
				return err
			}
			return winfs.PutPlace(f, placeName(f), program)
		},
		Take:  winfs.TakePlace,
		Again: true,
	}, true
}

// placeName is what a kept folder is called there: KeptBox, and which one where it is another.
func placeName(folder string) string {
	if name := filepath.Base(folder); !strings.EqualFold(name, "KeptBox") {
		return "KeptBox – " + name
	}
	return "KeptBox"
}

const canMark = true

// allowMarks has Windows ask for leave to put the Explorer's part in place, once, and says when the person has to sign in again for it.
func (u *ui) allowMarks(on, ask bool, say func(string)) error {
	if !on {
		say("")
		return nil
	}
	if !winfs.SignsThere() {
		if !ask {
			say(T("Turn this off and on again: Windows no longer has what it needs for the icons."))
			return nil
		}
		program, err := desktop.Program()
		if err == nil {
			err = winfs.AsAdmin(program, "signs-on")
		}
		if errors.Is(err, winfs.ErrRefused) {
			return errors.New(T("Windows needs your permission once for the icons."))
		}
		if err != nil {
			return err
		}
	}
	if u.c.ExplorerAsks() {
		say("")
		return nil
	}
	say(T("Sign out of Windows and in once if the icons do not show in File Explorer."))
	go func() {
		for range 300 {
			time.Sleep(2 * time.Second)
			if u.over.Load() || !u.c.Settings().InFileManager {
				return
			}
			if u.c.ExplorerAsks() {
				fyne.Do(func() { say("") })
				return
			}
		}
	}()
	return nil
}

// explorerWords are what this program does when it is started with one word: by itself as an administrator, and by the uninstaller.
func explorerWords(word string) (err error, known bool) {
	switch word {
	case "signs-on":
		dll, err := winfs.OwnSigns()
		if err == nil {
			err = winfs.PutSigns(dll)
		}
		return err, true
	case "signs-off":
		return winfs.TakeSigns(), true
	case "leave":
		err := errors.Join(winfs.MarkFolders(nil), winfs.LeavePlaces())
		if winfs.SignsThere() {
			program, e := desktop.Program()
			if e == nil {
				e = winfs.AsAdmin(program, "signs-off")
			}
			err = errors.Join(err, e)
		}
		return err, true
	}
	return nil, false
}

const canShare = false // the menu is there without asking

func inShareMenu() bool       { return false }
func setShareMenu(bool) error { return nil }
