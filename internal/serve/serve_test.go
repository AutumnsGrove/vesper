package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const testStamp = "r1.abc1234"

// testBuild is a stand-in for the SvelteKit output: one fallback document and one hashed asset.
func testBuild() fstest.MapFS {
	return fstest.MapFS{
		indexDocument: &fstest.MapFile{Data: []byte("<!doctype html><title>Vesper</title>")},
		"_app/immutable/app.js": &fstest.MapFile{
			Data: []byte("console.log('vesper')"),
		},
	}
}

func get(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	return rec
}

func TestHealthzHasExactlyTwoFields(t *testing.T) {
	rec := get(t, New(Options{Version: testStamp, Static: testBuild()}), "/healthz")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &fields); err != nil {
		t.Fatalf("body is not JSON: %v (%q)", err, rec.Body.String())
	}
	// The invariant is two fields, not two fields this test happens to know about.
	if len(fields) != 2 {
		t.Fatalf("healthz has %d fields, want exactly 2: %v", len(fields), keys(fields))
	}
	if got := string(fields["status"]); got != `"ok"` {
		t.Errorf("status = %s, want \"ok\"", got)
	}
	if got := string(fields["version"]); got != `"`+testStamp+`"` {
		t.Errorf("version = %s, want %q", got, testStamp)
	}
}

func TestHealthzRejectsPost(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/healthz", strings.NewReader("{}"))
	New(Options{Version: testStamp, Static: testBuild()}).ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestRootServesTheIndexDocument(t *testing.T) {
	rec := get(t, spa(testBuild()), "/")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "<title>Vesper</title>") {
		t.Errorf("body = %q, want the index document", body)
	}
}

func TestUnknownPathServesTheFallbackDocument(t *testing.T) {
	// A client-side route has no file behind it. Serving 404 here would break a refresh on the player.
	rec := get(t, spa(testBuild()), "/library/the-iliad")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "<title>Vesper</title>") {
		t.Errorf("body = %q, want the index document", body)
	}
}

func TestAssetsAreServedFromTheBuild(t *testing.T) {
	rec := get(t, spa(testBuild()), "/_app/immutable/app.js")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "console.log") {
		t.Errorf("body = %q, want the asset", body)
	}
}

func TestPathTraversalGetsTheFallback(t *testing.T) {
	// The build is the only thing that may be read. A cleaned path turns a traversal into a miss.
	for _, path := range []string{"/../../etc/passwd", "/..%2f..%2fetc/passwd", "//etc/passwd"} {
		rec := get(t, spa(testBuild()), path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want the fallback (200)", path, rec.Code)
			continue
		}
		if body := rec.Body.String(); strings.Contains(body, "root:") {
			t.Errorf("%s: served a file outside the build", path)
		}
	}
}

func TestStaticRejectsWrites(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/library", strings.NewReader("x"))
	spa(testBuild()).ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q, want %q", got, "GET, HEAD")
	}
}

func TestAnUnbuiltTreeIsNotFound(t *testing.T) {
	// On a fresh clone web/build/ holds only .gitkeep, because built output is never committed. That must
	// be a plain 404, not a 200 with an empty body and not a panic.
	build := fstest.MapFS{".gitkeep": &fstest.MapFile{}}

	rec := get(t, spa(build), "/")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestNilStaticFallsBackToTheEmbeddedBuild(t *testing.T) {
	// The default is the binary's own copy, which on a fresh clone holds only .gitkeep. The contract is
	// only that a request works without a panic, because embedding is a build concern, not a routing one.
	rec := getAs(t, New(Options{Version: testStamp}), "/", testLogin)

	if rec.Code != http.StatusNotFound && rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 404 (nothing built) or 200 (built)", rec.Code)
	}
}

func keys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
