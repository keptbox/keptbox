//go:build !linux

package desktop

import "errors"

// FileManager: Dolphin is Linux's; Windows and macOS will have their own ways (ADR 0046).
type FileManager struct{ Home, Config, Data, Plugins, Session string }

// ErrNoPlugins is a program that came without its file manager plugins.
var ErrNoPlugins = errors.New("no file manager plugins on this system yet")

// DefaultFileManager: none here.
func DefaultFileManager() (FileManager, error) { return FileManager{}, ErrNoPlugins }

// Apply: nothing here.
func (f FileManager) Apply(folders []string) (bool, error) { return false, ErrNoPlugins }

// Remove: nothing here.
func (f FileManager) Remove(folders []string) error { return nil }

// Unmark: nothing here.
func (f FileManager) Unmark(dir string) error { return nil }
