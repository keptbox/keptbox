package desktop

import (
	"errors"
	"net/http"
	"sync"
	"time"
)

// SetBeforePlace runs f as a file brought here is about to take its place, for tests.
func (e *Engine) SetBeforePlace(f func(rel string)) { e.beforePlace = f }

// MemoryKeyring is a keyring in memory, or none at all when Broken: the tests never touch the system's.
type MemoryKeyring struct {
	mu     sync.Mutex
	Kept   map[string]string
	Broken bool
}

var errNoKeyring = errors.New("no keyring here")

func (k *MemoryKeyring) Set(a, s string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.Broken {
		return errNoKeyring
	}
	k.Kept[a] = s
	return nil
}

func (k *MemoryKeyring) Get(a string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if s, ok := k.Kept[a]; ok && !k.Broken {
		return s, nil
	}
	return "", errNoKeyring
}

func (k *MemoryKeyring) Delete(a string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.Kept, a)
	return nil
}

// UseKeyring puts k in the system's keyring's place.
func UseKeyring(k Keyring) { keyring = k }

func init() { keyring = &MemoryKeyring{Kept: map[string]string{}} }

// SetSaveEvery sets how often a pass keeps what it has done; Known is how many paths the base knows.
func (e *Engine) SetSaveEvery(d time.Duration) { e.saveEvery = d }
func (e *Engine) Known() int                   { return len(e.base) }

// UseHTTP makes the client's session speak through hc, for tests of a network that fails.
func (c *Client) UseHTTP(hc *http.Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remote = NewRemote(c.s.Server, c.s.Token, hc)
}

// Touched is what the watcher heard changed since the last pass.
func (c *Client) Touched() map[string]time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]time.Time{}
	for k, v := range c.touched {
		out[k] = v
	}
	return out
}

// SetPatience makes the waits for the server short.
func SetPatience(answer, still time.Duration) (back func()) {
	a, s := answerWithin, stillFor
	answerWithin, stillFor = answer, still
	return func() { answerWithin, stillFor = a, s }
}

// RenameHere is renameHere, for a disk that does not tell large letters from small.
func RenameHere(from, to string) error { return renameHere(from, to) }
