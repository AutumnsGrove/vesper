package serve

import (
	"encoding/json"
	"net/http"
)

// healthDocument is the entire body of /healthz, and it has exactly two fields on purpose. A probe asks
// two questions: is the process up, and which build is it. Anything more is a status page, and a status
// page that reads the database is a page that goes down with the database.
type healthDocument struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// Healthz answers /healthz. It touches no database, no synthesis job and no lock, so it answers while
// the box is busy. It is also exempt from the identity lock: a probe has no Tailscale header, and a
// health check that needs a login cannot be the thing that tells you the login is broken.
func Healthz(version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := json.Marshal(healthDocument{Status: "ok", Version: version})
		if err != nil {
			// Unreachable with two strings, but an unhandled error here would be a silent empty body.
			http.Error(w, "health unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// A cached health check is a lie waiting to be told.
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(append(body, '\n'))
	})
}
