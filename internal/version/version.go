// Package version carries the build stamp. It is the only place the version lives: `make build` sets
// it with -ldflags, /healthz reports it, and nothing else derives it from a model name or a git call.
package version

// Version is the build stamp. A local `go build` says "dev"; `make build` says "r12.4f2a1c9", which is
// a commit count and a short hash, so the binary on the box can be traced back to a commit.
var Version = "dev"
