package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestNewer(t *testing.T) {
	cases := []struct {
		cur, latest string
		want        bool
	}{
		{"0.1.0", "v0.2.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"0.10.0", "v0.9.0", false},
		{"dev", "v0.2.0", false},
		{"0.1.0", "garbage", false},
	}
	for _, c := range cases {
		if got := Newer(c.cur, c.latest); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.cur, c.latest, got)
		}
	}
	if IsRelease("dev") || !IsRelease("0.1.0") {
		t.Error("IsRelease")
	}
}

// fakeGitHub serves one private release: 404 without the token, like GitHub.
func fakeGitHub(t *testing.T, token string) (*httptest.Server, []byte) {
	name := AssetName(runtime.GOOS, runtime.GOARCH)
	archive := tarGz(t, map[string]string{"README.md": "x", "hat": "NEW BINARY"})
	sum := sha256.Sum256(archive)
	sums := hex.EncodeToString(sum[:]) + "  " + name + "\nabc  other.tar.gz\n"

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/repos/o/hat/releases/latest":
			json.NewEncoder(w).Encode(map[string]any{"tag_name": "v1.2.3", "assets": []map[string]string{
				{"name": name, "url": srv.URL + "/repos/o/hat/releases/assets/1"},
				{"name": "checksums.txt", "url": srv.URL + "/repos/o/hat/releases/assets/2"},
			}})
		case "/repos/o/hat/releases/assets/1":
			if r.Header.Get("Accept") != "application/octet-stream" {
				t.Errorf("asset Accept = %q", r.Header.Get("Accept"))
			}
			w.Write(archive)
		case "/repos/o/hat/releases/assets/2":
			w.Write([]byte(sums))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, []byte(sums)
}

func TestPrivateRepoFallsBackToGHToken(t *testing.T) {
	srv, sums := fakeGitHub(t, "tok")
	var askedFor string
	s := &Source{Repo: "o/hat", APIBase: srv.URL, GHToken: func(_ context.Context, owner string) string {
		askedFor = owner
		return "tok"
	}}
	ctx := context.Background()
	rel, err := s.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if askedFor != "o" {
		t.Errorf("asked gh for %q's token, want the owner o", askedFor)
	}
	bin, err := s.Download(ctx, rel)
	if err != nil {
		t.Fatal(err)
	}
	if string(bin) != "NEW BINARY" {
		t.Fatalf("got %q", bin)
	}

	exe := filepath.Join(t.TempDir(), "hat")
	os.WriteFile(exe, []byte("OLD"), 0o755)
	if err := Replace(exe, bin); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(exe)
	st, _ := os.Stat(exe)
	if string(got) != "NEW BINARY" || st.Mode().Perm() != 0o755 {
		t.Fatalf("replaced = %q %v", got, st.Mode())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".hat-update-*"))
	if len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}

	name := AssetName(runtime.GOOS, runtime.GOARCH)
	if err := Verify(sums, name, []byte("tampered")); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Errorf("Verify tampered = %v", err)
	}
}

func TestNoTokenExplains404(t *testing.T) {
	srv, _ := fakeGitHub(t, "tok")
	s := &Source{Repo: "o/hat", APIBase: srv.URL}
	_, err := s.Latest(context.Background())
	if err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("err = %v", err)
	}
}
