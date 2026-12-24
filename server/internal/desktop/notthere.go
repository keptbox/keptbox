package desktop

import (
	"errors"
	"io"
	"net"
	"net/url"
)

// NotThereWords is what is said when nobody answers at the server's address; the window has it in each language.
const NotThereWords = "The server cannot be reached. Check its address."

// NotThere says whether nobody answers at the server's address, or the line to it was cut. By the kind of error: its words are the
// system's own, on each another. A server that answers something wrong, as a certificate that is not good, is not one of these.
func NotThere(err error) bool {
	var name *net.DNSError
	var op *net.OpError
	if errors.As(err, &name) || errors.As(err, &op) && (op.Op == "dial" || op.Op == "read" || op.Op == "write") {
		return true
	}
	var asked *url.Error
	return errors.As(err, &asked) && (asked.Timeout() || errors.Is(asked, io.EOF) || errors.Is(asked, io.ErrUnexpectedEOF))
}

// words is err as it is kept for the window.
func words(err error) string {
	if NotThere(err) {
		return NotThereWords
	}
	return err.Error()
}
