package pgrun

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// A PostgreSQL that already runs where KeptBox can reach it, for the setup to offer: on this machine's
// usual port, or, in Docker, a container named as the usual examples name it.
var (
	knownHosts   = []string{"localhost", "postgres", "db", "postgresql"}
	knownSockets = []string{"/run/postgresql", "/var/run/postgresql", "/tmp"}
)

// Running lists where a PostgreSQL answers: host names (the port is the usual 5432) and socket folders.
// It only knocks: it does not sign in, and it takes less than a second.
func Running(ctx context.Context) []string {
	return running(ctx, knownHosts, knownSockets, "5432")
}

func running(ctx context.Context, hosts, sockets []string, port string) []string {
	ctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	found := make([]bool, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var d net.Dialer
			if c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(h, port)); err == nil {
				c.Close()
				found[i] = true
			}
		}()
	}
	wg.Wait()
	var out []string
	for i, h := range hosts {
		if found[i] {
			out = append(out, h)
		}
	}
	for _, s := range sockets {
		if fi, err := os.Stat(filepath.Join(s, ".s.PGSQL."+port)); err == nil && fi.Mode()&os.ModeSocket != 0 {
			out = append(out, s)
		}
	}
	return out
}
