package muffincluster

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshot(t *testing.T) {
	valid := " \n{\"nodes\":[]}\n"
	atLimit := "{}" + strings.Repeat(" ", maxBytes-2)
	for _, tc := range []struct {
		name string
		data string
		want int
	}{
		{"verbatim", valid, http.StatusOK},
		{"limit", atLimit, http.StatusOK},
		{"oversize", atLimit + " ", http.StatusServiceUnavailable},
		{"array", "[]", http.StatusServiceUnavailable},
		{"null", "null", http.StatusServiceUnavailable},
		{"truncated", "{", http.StatusServiceUnavailable},
		{"multiple", "{}{}", http.StatusServiceUnavailable},
		{"invalid utf8", "{\"x\":\"\xff\"}", http.StatusServiceUnavailable},
		{"empty", "", http.StatusServiceUnavailable},
		{"missing", "", http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.name != "missing" {
				if err := os.WriteFile(filepath.Join(dir, snapshotName), []byte(tc.data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			w := httptest.NewRecorder()
			serveSnapshot(w, httptest.NewRequest(http.MethodGet, "/", nil), dir)
			if w.Code != tc.want || !json.Valid(w.Body.Bytes()) {
				t.Fatalf("status %d, expected valid JSON with status %d", w.Code, tc.want)
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("missing response protections")
			}
			if tc.want == http.StatusOK && w.Body.String() != tc.data {
				t.Fatal("snapshot content changed")
			}
			if tc.want != http.StatusOK && strings.Contains(w.Body.String(), dir) {
				t.Fatal("local error detail exposed")
			}
		})
	}
}

func TestSnapshotRejectsParameters(t *testing.T) {
	for _, tc := range []struct {
		method, target, body string
		want                 int
	}{
		{http.MethodGet, "/?file=other", "", http.StatusBadRequest},
		{http.MethodGet, "/?command=status", "", http.StatusBadRequest},
		{http.MethodGet, "/", "{}", http.StatusBadRequest},
		{http.MethodPost, "/", "", http.StatusMethodNotAllowed},
	} {
		w := httptest.NewRecorder()
		serveSnapshot(w, httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body)), t.TempDir())
		if w.Code != tc.want {
			t.Fatalf("%s %s returned %d, want %d", tc.method, tc.target, w.Code, tc.want)
		}
	}
}

func TestSnapshotRejectsNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, snapshotName)
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	if _, ok := readSnapshot(dir); ok {
		t.Fatal("accepted directory")
	}
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "other")
		if err := os.WriteFile(target, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, snapshotName)); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, ok := readSnapshot(dir); ok {
			t.Fatal("accepted symlink")
		}
	})
}
