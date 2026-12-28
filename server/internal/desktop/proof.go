package desktop

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/nearby"
)

// Over https the certificate says who the server is. Over plain http nothing does, and an address like 192.168.1.5 is on every
// network: a laptop in a café asked whoever has it there, with the session, every half a minute. So each connection has to prove
// that the server is at its other end before anything else goes over it, with the key the server gave once (ADR 0026). It is
// the connection that proves itself and not the address: there is no moment between the proof and its use.

// proofWithin is how long the other end may take for it.
var proofWithin = 15 * time.Second

// errStranger is of somebody at the server's address who cannot prove to be the server.
var errStranger = errors.New(StrangerWords)

// StrangerWords is what is said then.
const StrangerWords = "Another device answers at the server's address. It was sent nothing. If your server is new, sign in again."

// Stranger says whether err is of that.
func Stranger(err error) bool { return errors.Is(err, errStranger) }

// ProvenBy gives the key the server proves itself with; "" when it has none.
func (r *Remote) ProvenBy(key string) { r.key.Store(&key) }

func (r *Remote) provenBy() string {
	if k := r.key.Load(); k != nil {
		return *k
	}
	return ""
}

// address is where the server is: https://host[:port], without the trailing slash.
func (r *Remote) address() string { return *r.base.Load() }

// learnProof gets the key, over the connection that is signed in. A server that sends on to its own https address needs none: from
// then on it is asked there, and the session no more goes to its http address first.
func (r *Remote) learnProof(ctx context.Context) error {
	base, err := url.Parse(r.address())
	if err != nil || base.Scheme != "http" || r.provenBy() != "" {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	res, err := r.do(ctx, http.MethodGet, homeKeyAt, nil, nil)
	if IsStatus(err, http.StatusNotFound) {
		return nil // from before there was one
	}
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if at := res.Request; at != nil && at.URL.Scheme == "https" {
		if at.URL.Path == base.Path+homeKeyAt { // sameServer has seen to it that it is the same host
			to := strings.TrimRight("https://"+at.URL.Host+base.Path, "/")
			r.base.Store(&to)
		}
		return nil
	}
	var got struct{ Key string }
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&got); err != nil {
		return err
	}
	if k, err := hex.DecodeString(got.Key); err != nil || len(k) != sha256.Size {
		return errors.New("the server gave no key")
	}
	r.ProvenBy(got.Key)
	return nil
}

const (
	homeKeyAt = "/api/v1/server/home-key"
	proofAt   = "/api/v1/server/proof"
)

// dial opens a connection, and for plain http lets nobody but the server have it.
func (r *Remote) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	key, base := r.provenBy(), r.address()
	u, err := url.Parse(base)
	if err != nil || key == "" || u.Scheme != "http" {
		return conn, nil
	}
	// To the server itself, or to a proxy the person has set for the way out of their network.
	direct := strings.EqualFold(addr, net.JoinHostPort(u.Hostname(), port(u)))
	if !direct && strings.HasSuffix(addr, ":443") {
		return conn, nil // its https address: there the certificate says who it is
	}
	if !nearby.Host(u.Hostname()) {
		return conn, nil // over the internet, where the server proves itself to nobody: anyone there could pass the proof on
	}
	ends, err := prove(ctx, conn, base, key, direct)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if ends { // it is the server, or a proxy before it, that wants a new connection for each question
		conn.Close()
		return d.DialContext(ctx, network, addr)
	}
	return conn, nil
}

// prove asks who is at the other end of conn for the proof, and leaves conn as if new. ends says that the other end closes it now.
func prove(ctx context.Context, conn net.Conn, base, key string, direct bool) (ends bool, err error) {
	defer func() {
		if err != nil && !errors.Is(err, errStranger) {
			err = fmt.Errorf("the server did not say who it is: %w", err)
		}
	}()
	secret, err := hex.DecodeString(key)
	if err != nil {
		return false, err
	}
	nonce := rand.Text()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+proofAt+"?nonce="+nonce, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", Agent)
	conn.SetDeadline(time.Now().Add(proofWithin))
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	if direct {
		err = req.Write(conn)
	} else {
		err = req.WriteProxy(conn)
	}
	if err != nil {
		stop()
		return false, err
	}
	const most = 4 << 10
	br := bufio.NewReader(io.LimitReader(conn, 64<<10))
	res, err := http.ReadResponse(br, req)
	if err != nil {
		stop()
		return false, err
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if !stop() && ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil {
		return false, err
	}
	var got struct{ Proof string }
	if res.StatusCode != http.StatusOK || len(b) > most || json.Unmarshal(b, &got) != nil {
		return false, errStranger
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("keptbox-home:" + nonce))
	if proof, err := hex.DecodeString(got.Proof); err != nil || !hmac.Equal(proof, mac.Sum(nil)) {
		return false, errStranger
	}
	if res.Close || br.Buffered() > 0 {
		return true, nil
	}
	return false, conn.SetDeadline(time.Time{})
}
