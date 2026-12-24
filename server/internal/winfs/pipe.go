//go:build windows

package winfs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The Explorer's part (desktop/windows/marks) asks on a pipe what each file is: a path, and a word back (ADR 0091). One question a
// connection. The pipe is this person's alone: nobody else may ask, or answer in the program's place.

// PipeName is the pipe of the person who runs this.
func PipeName() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return `\\.\pipe\KeptBox-` + u.User.Sid.String(), nil
}

const maxAsked = 4096 * 3 // a path as long as they get

// Answer answers on the pipe called name until ctx ends.
func Answer(ctx context.Context, name string, answer func(path string) string) error {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	only, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + u.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	at, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: only}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	const both, first = windows.PIPE_ACCESS_DUPLEX, windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	const how = windows.PIPE_TYPE_MESSAGE | windows.PIPE_READMODE_MESSAGE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS
	const several = 4 // the Explorer has several windows, and other programs have its file window
	var pipes []windows.Handle
	for i := range several {
		flags := uint32(both)
		if i == 0 {
			flags |= first
		}
		h, err := windows.CreateNamedPipe(at, flags, how, several, 64, maxAsked, 0, sa)
		if err != nil {
			for _, h := range pipes {
				windows.CloseHandle(h)
			}
			return fmt.Errorf("the pipe for the Explorer: %w", err)
		}
		pipes = append(pipes, h)
	}
	var all sync.WaitGroup
	for _, h := range pipes {
		all.Go(func() {
			defer windows.CloseHandle(h)
			buf := make([]byte, maxAsked)
			for ctx.Err() == nil {
				err := windows.ConnectNamedPipe(h, nil)
				if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) && !errors.Is(err, windows.ERROR_NO_DATA) {
					return
				}
				var n uint32
				if ctx.Err() == nil && windows.ReadFile(h, buf, &n, nil) == nil && n > 0 {
					if said := answer(string(buf[:n])); said != "" {
						windows.WriteFile(h, []byte(said), &n, nil)
						windows.FlushFileBuffers(h) // read before it is cut off
					}
				}
				windows.DisconnectNamedPipe(h)
			}
		})
	}
	<-ctx.Done()
	ended := make(chan struct{})
	go func() { all.Wait(); close(ended) }()
	for { // each waits for somebody to come
		select {
		case <-ended:
			return nil
		default:
		}
		if h, err := windows.CreateFile(at, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0); err == nil {
			windows.CloseHandle(h)
		} else {
			windows.SleepEx(5, false)
		}
	}
}

// MarkFolders writes down which folders the Explorer's part is to ask about; none takes the note away.
func MarkFolders(folders []string) error {
	if len(folders) == 0 {
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\KeptBox`, registry.SET_VALUE)
		if err != nil {
			return nil
		}
		defer k.Close()
		if err := k.DeleteValue("Folders"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\KeptBox`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringsValue("Folders", folders)
}

// Changed has the Explorer ask again about one file or folder it shows.
func Changed(path string) {
	if p, err := windows.UTF16PtrFromString(path); err == nil {
		changeNotify.Call(0x00002000, 0x0005|0x3000, uintptr(unsafe.Pointer(p)), 0) // SHCNE_UPDATEITEM, SHCNF_PATHW without waiting
	}
}
