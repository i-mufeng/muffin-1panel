package muffincluster

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const officeSample = `{"version":1,"at":1,"interval":30,"metrics":false,"items":[]}`

func TestOfficeSnapshotFormat(t *testing.T) {
	for _, s := range []string{
		officeSample,
		`{"items":[{"ok":true}],"metrics":true,"interval":30,"at":1700000000,"version":1}`,
	} {
		if !validOfficeSnapshot([]byte(s)) {
			t.Error("valid office snapshot rejected")
		}
	}
	for _, s := range []string{
		"", "null", "[]", "{}", officeSample + " {}", officeSample + "\xff",
		strings.Replace(officeSample, `"version":1`, `"version":2`, 1),
		strings.Replace(officeSample, `"version":1`, `"Version":1`, 1),
		strings.Replace(officeSample, `"at":1`, `"at":0`, 1),
		strings.Replace(officeSample, `"at":1`, `"at":1700000000000`, 1),
		strings.Replace(officeSample, `"at":1`, `"at":1.5`, 1),
		strings.Replace(officeSample, `"at":1`, `"at":1,"at":1`, 1),
		strings.Replace(officeSample, `"at":1`, `"at":1,"extra":0`, 1),
		strings.Replace(officeSample, "30", "60", 1),
		strings.Replace(officeSample, `"metrics":false,`, "", 1),
		strings.Replace(officeSample, "false", "null", 1),
		strings.Replace(officeSample, "false", "1", 1),
		strings.Replace(officeSample, "[]", "{}", 1),
		strings.Replace(officeSample, "[]", "null", 1),
	} {
		if validOfficeSnapshot([]byte(s)) {
			t.Errorf("accepted malformed snapshot %q", s)
		}
	}
}

func TestOfficeRequest(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		method, path, body string
		chunked            bool
		want               int
	}{
		{http.MethodGet, "/", "", false, 503},
		{http.MethodGet, "/?", "", false, 400},
		{http.MethodGet, "/?file=other", "", false, 400},
		{http.MethodGet, "/", "{}", false, 400},
		{http.MethodGet, "/", "", true, 400},
		{http.MethodPost, "/", "", false, 405},
		{http.MethodHead, "/", "", false, 405},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.chunked {
			r.TransferEncoding = []string{"chunked"}
		}
		w := httptest.NewRecorder()
		serveOffice(w, r, dir, 0)
		if w.Code != tc.want || w.Header().Get("Cache-Control") != "no-store" ||
			strings.Contains(w.Body.String(), dir) || (tc.want == 405 && w.Header().Get("Allow") != "GET") {
			t.Errorf("%+v: got %d, headers %v", tc, w.Code, w.Header())
		}
	}
}
