package desktop

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
)

// NotThereWords is what is said when nobody answers at the server's address; the window has it in each language.
const NotThereWords = "The server cannot be reached. Check its address."

// NotThere says whether nobody answers at the server's address, or somebody else, or the line to it was cut. By the kind of error: its words are the
// system's own, on each another. A server that answers something wrong, as a certificate that is not good, is not one of these.
func NotThere(err error) bool {
	var name *net.DNSError
	var op *net.OpError
	if errors.Is(err, errStranger) || errors.As(err, &name) || errors.As(err, &op) && (op.Op == "dial" || op.Op == "read" || op.Op == "write") {
		return true
	}
	var asked *url.Error
	return errors.As(err, &asked) && (asked.Timeout() || errors.Is(asked, io.EOF) || errors.Is(asked, io.ErrUnexpectedEOF))
}

// GoneThereWords is what is said when a kept folder is not on the server any more: "not found" alone helped nobody (the owner, 2026-12-26).
const GoneThereWords = "This folder was deleted on the server. Bring it back from the trash there, or stop keeping it here and add it again. Nothing is deleted on this computer."

// errGoneThere is a "not found" of the kept folder itself, not of something in it.
var errGoneThere = errors.New(GoneThereWords)

// ofFolder is err, which ended the pass of the folder id: when that says "not found", the folder itself is asked for, as it may have been
// something in it that went away in the middle of the pass.
func (r *Remote) ofFolder(ctx context.Context, id string, err error) error {
	if !IsStatus(err, http.StatusNotFound) {
		return err
	}
	if e := r.json(ctx, http.MethodGet, "/api/v1/nodes/"+url.PathEscape(id)+"/children?limit=1", nil, nil, nil); IsStatus(e, http.StatusNotFound) {
		return errGoneThere
	}
	return err
}

// words is err as it is kept for the window.
func words(err error) string {
	if Stranger(err) {
		return StrangerWords
	}
	if NotThere(err) {
		return NotThereWords
	}
	var on *SentOnError
	if errors.As(err, &on) {
		return on.Error()
	}
	return err.Error()
}
