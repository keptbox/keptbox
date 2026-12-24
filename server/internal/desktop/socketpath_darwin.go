package desktop

import (
	"net"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// SocketPath is where the socket is: in a folder of the person's own, beside the settings.
func SocketPath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(config, "KeptBox"), 0o700); err != nil {
		return "", err
	}
	return filepath.Join(config, "KeptBox", "run", "desktop.sock"), nil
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
	var cred *unix.Xucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	}); err != nil || cerr != nil {
		return false
	}
	return int(cred.Uid) == os.Getuid()
}
