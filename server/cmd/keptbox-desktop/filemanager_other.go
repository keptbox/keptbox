//go:build !darwin && !windows

package main

import "github.com/keptbox/keptbox/server/internal/desktop"

// Dolphin's marks and places go together, as one setting (inFileManager).
func sidebar() (desktop.Sidebar, bool) { return desktop.Sidebar{}, false }

const canMark = false

func explorerWords(string) (error, bool) { return nil, false }

func (u *ui) allowMarks(_, _ bool, _ func(string)) error { return nil }
