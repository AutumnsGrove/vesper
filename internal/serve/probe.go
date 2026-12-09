package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// probeTimeout bounds the whole health probe. A container health check that outlives its interval reports
// "unhealthy" for a process that is merely slow, so it fails fast and says so.
const probeTimeout = 2 * time.Second

// probeBodyLimit is all a health document can be. Reading an unbounded body from a probe would let a
// misbehaving server feed the checker forever.
const probeBodyLimit = 4 << 10

// Probe asks a running Vesper whether it is up, by requesting /healthz and checking the answer.
//
// It exists because the container runs on distroless: no shell, no curl, no wget, so a HEALTHCHECK that
// shells out cannot work. The binary probes itself instead, which also means the check and the endpoint
// cannot drift apart. addr is the same address the server was given, so "127.0.0.1:8900" or a full URL
// both work.
func Probe(ctx context.Context, addr string) error {
	url := addr
	if !strings.Contains(url, "://") {
		url = "http://" + url
	}
	url = strings.TrimSuffix(url, "/") + "/healthz"

	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("probe %s: %w", url, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, probeBodyLimit))
	if err != nil {
		return fmt.Errorf("probe %s: read body: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("probe %s: status %d: %s", url, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var doc healthDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return fmt.Errorf("probe %s: health document: %w", url, err)
	}
	if doc.Status != "ok" {
		return fmt.Errorf("probe %s: status %q, want ok", url, doc.Status)
	}
	return nil
}
