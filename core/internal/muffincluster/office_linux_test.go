package muffincluster

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestOfficeFile(t *testing.T) {
	for _, name := range []string{
		"ok", "limit", "oversize", "empty", "invalid", "directory", "fifo",
		"hardlink", "symlink", "directory symlink", "file mode", "directory mode", "owner",
	} {
		t.Run(name, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			dir := t.TempDir()
			must(os.Chmod(dir, 0700))
			path := filepath.Join(dir, officeName)
			owner := uint32(os.Geteuid())
			data := " \n" + officeSample + "\n"
			switch name {
			case "limit", "oversize":
				data += strings.Repeat(" ", maxOfficeBytes-len(data))
				if name == "oversize" {
					data += " "
				}
			case "empty":
				data = ""
			case "invalid":
				data = `{"unexpected":true}`
			}
			switch name {
			case "directory":
				must(os.Mkdir(path, 0700))
			case "fifo":
				must(unix.Mkfifo(path, 0600))
			case "symlink":
				must(os.WriteFile(path+".other", []byte(data), 0600))
				must(os.Symlink(path+".other", path))
			default:
				must(os.WriteFile(path, []byte(data), 0600))
				must(os.Chmod(path, 0600))
				switch name {
				case "hardlink":
					must(os.Link(path, path+".other"))
				case "directory symlink":
					link := filepath.Join(t.TempDir(), "alias")
					must(os.Symlink(dir, link))
					dir = link
				case "file mode":
					must(os.Chmod(path, 0644))
				case "directory mode":
					must(os.Chmod(dir, 0755))
				case "owner":
					owner++
				}
			}
			w := httptest.NewRecorder()
			serveOffice(w, httptest.NewRequest(http.MethodGet, "/", nil), dir, owner)
			if name == "ok" || name == "limit" {
				if w.Code != 200 || w.Body.String() != data ||
					w.Header().Get("Cache-Control") != "no-store" ||
					w.Header().Get("X-Content-Type-Options") != "nosniff" ||
					w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
					t.Fatalf("expected verbatim JSON, got %d, %d bytes", w.Code, w.Body.Len())
				}
			} else if w.Code != 503 || w.Body.String() != `{"code":503,"message":"Office snapshot unavailable"}` {
				t.Fatalf("expected generic 503, got %d, %d bytes", w.Code, w.Body.Len())
			}
		})
	}
}
