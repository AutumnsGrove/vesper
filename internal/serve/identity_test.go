package serve

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const testLogin = "autumn@example.com"

// getAs sends a GET the way `tailscale serve` would, with the login it vouches for.
func getAs(t *testing.T, handler http.Handler, path, login string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if login != "" {
		req.Header.Set(identityHeader, login)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestEveryRouteButHealthzRefusesAnAnonymousCaller(t *testing.T) {
	handler := New(Options{Version: testStamp, Static: testBuild()})

	// The player, an asset, an API path that does not exist yet and one that never will: the lock sits in
	// front of the mux, so what is registered behind it does not matter.
	for _, path := range []string{"/", "/library/the-iliad", "/_app/immutable/app.js", "/api/v1/documents", "/audio/x", "/nope"} {
		rec := getAs(t, handler, path, "")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s with no login = %d, want 401", path, rec.Code)
		}
	}
}

func TestHealthzNeedsNoLogin(t *testing.T) {
	rec := getAs(t, New(Options{Version: testStamp, Static: testBuild()}), "/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz with no login = %d, want 200", rec.Code)
	}
}

func TestABlankLoginIsNoLogin(t *testing.T) {
	// A proxy that sets the header empty has vouched for nobody.
	rec := getAs(t, New(Options{Version: testStamp, Static: testBuild()}), "/", "   ")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET / with a blank login = %d, want 401", rec.Code)
	}
}

func TestALoginReachesThePlayerAndTheHandler(t *testing.T) {
	var seen string
	handler := requireIdentity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = Identity(r.Context())
	}))

	rec := getAs(t, handler, "/anything", testLogin)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if seen != testLogin {
		t.Errorf("Identity(ctx) = %q, want %q", seen, testLogin)
	}
	if got := Identity(t.Context()); got != "" {
		t.Errorf("Identity on a bare context = %q, want empty", got)
	}
}
