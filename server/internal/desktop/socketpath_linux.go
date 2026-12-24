package desktop

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// SocketPath is where the socket is: in the person's runtime folder, which only they can enter.
func SocketPath() (string, error) {
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" || !filepath.IsAbs(run) {
		return "", errors.New("XDG_RUNTIME_DIR is not set: no socket for the file manager")
	}
	return filepath.Join(run, "keptbox", "desktop.sock"), nil
}

// samePerson is a connection from a program of this person: the system says who is at the other end.
func samePerson(conn net.Conn) bool {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *syscall.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || cerr != nil {
		return false
	}
	return int(cred.Uid) == os.Getuid()
}
