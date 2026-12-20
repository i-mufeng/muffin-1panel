// Package muffincluster serves a locally collected, pre-redacted snapshot.
package muffincluster

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"unicode/utf8"
)

const (
	snapshotDir  = "/run/muffin-panel"
	snapshotName = "snapshot.json"
	maxBytes     = 512 << 10
)

// Snapshot runs behind the panel's authenticated, administrator-only route.
func Snapshot(w http.ResponseWriter, r *http.Request) {
	serveSnapshot(w, r, snapshotDir)
}

func serveSnapshot(w http.ResponseWriter, r *http.Request, dir string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":400,"message":"Snapshot takes no parameters"}`)
		return
	}
	data, ok := readSnapshot(dir)
	if !ok {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code":503,"message":"Cluster snapshot unavailable"}`)
		return
	}
	_, _ = w.Write(data)
}

func readSnapshot(dir string) ([]byte, bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	defer root.Close()

	before, err := root.Lstat(snapshotName)
	if err != nil || !before.Mode().IsRegular() || before.Size() > maxBytes {
		return nil, false
	}
	f, err := root.Open(snapshotName)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		return nil, false
	}
	// Bound the read even if the collector writes while the file is open.
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) > maxBytes || !utf8.Valid(data) || !json.Valid(data) {
		return nil, false
	}
	return data, bytes.TrimSpace(data)[0] == '{'
}
