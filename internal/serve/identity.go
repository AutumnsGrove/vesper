package serve

import (
	"context"
	"net/http"
	"strings"
)

// identityHeader is what `tailscale serve` sets on a request that arrived over the tailnet. The process
// listens on loopback only, so the proxy is the only thing that can put a request in front of it, and the
// proxy overwrites this header rather than forwarding one a client sent. Something running on the same box
// could set it by hand, which is why the listener refusing every non-loopback address matters as much as
// this check does.
const identityHeader = "Tailscale-User-Login"

// healthPath is the one route the lock lets through. A probe that needed an identity would be a probe that
// could not tell a dead process from a missing header, and the container's own health check has none to send.
const healthPath = "/healthz"

type identityKey struct{}

// Identity is the login the proxy vouched for, for a handler that wants to record who did something.
// It is empty only on /healthz, which is exempt, so a handler behind the lock can rely on it.
func Identity(ctx context.Context) string {
	login, _ := ctx.Value(identityKey{}).(string)
	return login
}

// requireIdentity refuses every request that carries no login, except /healthz. It wraps the whole mux
// rather than each route, so a route added next month is locked by default and the exemption is the thing
// that has to be argued for. This is a private reading library (AGENTS.md).
func requireIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == healthPath {
			next.ServeHTTP(w, r)
			return
		}
		login := strings.TrimSpace(r.Header.Get(identityHeader))
		if login == "" {
			// The header is a fact about the connection, not a credential a person types, so there is nothing
			// to retry with. Say where the page lives instead of leaving a bare 401.
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "this is a private library: open it through the tailnet address, not the box's own port", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, login)))
	})
}
