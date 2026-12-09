package serve

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeAcceptsAHealthyVesper(t *testing.T) {
	server := httptest.NewServer(Healthz("r12.4f2a1c9"))
	defer server.Close()

	if err := Probe(context.Background(), server.URL); err != nil {
		t.Fatalf("Probe(%s): %v", server.URL, err)
	}
}

// TestProbeTakesABareAddress is the container's case: the health check is handed the same "host:port" the
// server was given, so it has to build the URL itself rather than needing a scheme.
func TestProbeTakesABareAddress(t *testing.T) {
	server := httptest.NewServer(Healthz("dev"))
	defer server.Close()

	addr := strings.TrimPrefix(server.URL, "http://")
	if err := Probe(context.Background(), addr); err != nil {
		t.Fatalf("Probe(%s): %v", addr, err)
	}
}

func TestProbeRefusesABadAnswer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler http.Handler
		want    string
	}{
		{
			name: "server error",
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "database is on fire", http.StatusInternalServerError)
			}),
			want: "500",
		},
		{
			// A 200 that says it is not ok is the failure the two-field document exists to report.
			name: "not ok",
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"status":"degraded","version":"dev"}`))
			}),
			want: "degraded",
		},
		{
			// Something else on the port is not Vesper. Saying so beats reporting the port as healthy.
			name: "not a health document",
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("hello"))
			}),
			want: "health document",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()

			err := Probe(context.Background(), server.URL)
			if err == nil {
				t.Fatalf("Probe(%s) = nil error, want %q", server.URL, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestProbeReportsAProcessThatIsNotListening(t *testing.T) {
	// A listener that is closed gives an address nothing answers on, without guessing a port number.
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if err := Probe(context.Background(), addr); err == nil {
		t.Fatalf("Probe(%s) = nil error, want a connection failure", addr)
	}
}
