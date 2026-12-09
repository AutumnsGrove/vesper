// Package serve is the one HTTP surface: the read-along player, the /api/v1 endpoints, and /healthz.
//
// It is deliberately the only net/http server in the binary. Every other package takes data and returns
// data or an error; nothing else opens a socket. That keeps the listener, the identity lock and the
// static handler in one place, where they can be read in one sitting.
package serve

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/AutumnsGrove/vesper/web"
)

// indexDocument is the single fallback document the SvelteKit build produces, because the app routes on
// the client (web/src/routes/+layout.ts). Every unknown path gets it instead of a 404.
const indexDocument = "index.html"

// shutdownGrace bounds how long a cancelled process waits for connections to finish. A chapter being
// streamed to a phone is not worth keeping the box awake for, and the player resumes from its position.
const shutdownGrace = 5 * time.Second

// Options is what the server cannot know by itself.
type Options struct {
	// Version is the build stamp /healthz reports.
	Version string

	// Static is the built frontend. Nil means the copy embedded in the binary, which is what the box
	// runs. A test passes an in-memory tree so it does not need a SvelteKit build to exercise routing.
	Static fs.FS

	// Logger takes the listen line and the server's own errors. Nil discards both.
	Logger *slog.Logger

	// API is the library behind /api/v1 and /audio. Nil serves only the player and /healthz, which is what the
	// routing tests want and what a build with no database would be.
	API *API
}

// New returns the handler. It is a plain http.Handler, so tests drive it without a listener and the
// server wrapper stays three lines long.
func New(opts Options) http.Handler {
	build := opts.Static
	if build == nil {
		build = web.Build()
	}
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", Healthz(opts.Version))
	if opts.API != nil {
		opts.API.register(mux)
	}
	mux.Handle("/", spa(build))
	// Wrapped last and as a whole: everything registered above is behind the lock unless healthPath says
	// otherwise, including the player itself.
	return requireIdentity(mux)
}

// Run listens on addr until ctx is cancelled, then shuts down with a bounded grace period. It returns
// the listener's error if the address is taken or refused, so the command can report it and exit.
func Run(ctx context.Context, addr string, opts Options) error {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           New(opts),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		// No WriteTimeout on purpose: a chapter is streamed with range requests, and a slow phone on the
		// tailnet is a slow connection, not a fault. /healthz does not wait on anything, so a stalled
		// client cannot make the process look unhealthy.
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	errs := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", addr, "version", opts.Version)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		// WithoutCancel: the shutdown deadline must outlive the cancellation that triggered it.
		grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
		defer cancel()
		return server.Shutdown(grace)
	}
}

// spa serves the embedded build, with the client-side fallback. The path is cleaned against "/" before
// it reaches the filesystem, so a request for "/../etc/passwd" is a miss that gets the fallback document
// rather than a file outside the build.
func spa(build fs.FS) http.Handler {
	// No index document means no app. A fresh clone has only web/build/.gitkeep, and the honest answer is
	// a 404 that says what to run, not a 200 with a directory listing of the embed.
	if _, err := fs.Stat(build, indexDocument); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "the frontend has not been built yet (run make web)", http.StatusNotFound)
		})
	}

	files := http.FileServerFS(build)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = indexDocument
		}
		if info, err := fs.Stat(build, name); err != nil || info.IsDir() {
			name = indexDocument
		}

		// FileServerFS redirects "/index.html" to "./", so the fallback is requested as the root
		// directory and the file server serves the index document itself. Asking for the file by name
		// would be a redirect loop.
		target := "/"
		if name != indexDocument {
			target = "/" + name
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = target
		files.ServeHTTP(w, clone)
	})
}
