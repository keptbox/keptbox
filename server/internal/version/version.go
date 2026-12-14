// Package version holds build information, set at link time:
//
//	go build -ldflags "-X github.com/keptbox/keptbox/server/internal/version.Version=v0.1.0 \
//	  -X github.com/keptbox/keptbox/server/internal/version.Commit=abc123"
package version

import "runtime"

var (
	Version = "dev"
	Commit  = "unknown"
)

func String() string {
	return "kept " + Version + " (" + Commit + ", " + runtime.Version() + ")"
}
