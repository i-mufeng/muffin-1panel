package muffincluster

import (
	"encoding/json"
	"io"
	"net/http"
)

const (
	officeDir      = "/run/muffin-office-monitor"
	officeName     = "office.json"
	maxOfficeBytes = 2 << 20
)

// Office serves only the local collector's redacted snapshot. Authentication
// and same-origin restrictions are applied by the panel router.
func Office(w http.ResponseWriter, r *http.Request) {
	serveOffice(w, r, officeDir, 0)
}

func serveOffice(w http.ResponseWriter, r *http.Request, dir string, owner uint32) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":400,"message":"Office snapshot takes no parameters"}`)
		return
	}
	data, ok := readOfficeFile(dir, owner)
	if !ok || !validOfficeSnapshot(data) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code":503,"message":"Office snapshot unavailable"}`)
		return
	}
	_, _ = w.Write(data)
}

func validOfficeSnapshot(data []byte) bool {
	var version, interval int
	var at int64
	var metrics bool
	var items json.RawMessage
	fields := map[string]any{
		"version": &version, "at": &at, "interval": &interval,
		"metrics": &metrics, "items": &items,
	}
	// exactObject consumes each permitted field once. Age is displayed by
	// the client, so an old but valid snapshot remains readable.
	return exactObject(data, fields) == nil && len(fields) == 0 &&
		version == 1 && at > 0 && at <= 253402300799 && interval == 30 &&
		len(items) > 0 && items[0] == '['
}
