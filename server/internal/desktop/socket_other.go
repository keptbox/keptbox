//go:build !linux && !windows && !darwin

package desktop

import (
	"context"
	"errors"
	"net"
)

// ErrRunning is a socket another KeptBox is answering on.
var ErrRunning = errors.New("another KeptBox is running")

// SocketPath: the file manager's socket is Linux's for now (ADR 0046); Windows and macOS have their own ways.
func SocketPath() (string, error) { return "", errors.New("no file manager socket on this system yet") }

// Listen: none here.
func Listen(sock string) (net.Listener, error) {
	return nil, errors.New("no file manager socket on this system yet")
}

// Serve: none here.
func (c *Client) Serve(ctx context.Context, l net.Listener) error {
	return errors.New("no file manager socket on this system yet")
}

// Ask: none here.
func Ask(sock, op string) error { return errors.New("no file manager socket on this system yet") }

// AskAbout: none here.
func AskAbout(sock, op, p, see string) error {
	return errors.New("no file manager socket on this system yet")
}

// ServeMarks does nothing here.
func (c *Client) ServeMarks(ctx context.Context, sock string) error {
	return errors.New("no file manager socket on this system yet")
}
