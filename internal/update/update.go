// Package update replaces the running hat binary with a GitHub release.
//
// Releases are built by GoReleaser in CI: one hat_<os>_<arch>.tar.gz per
// platform and a checksums.txt. A public repo needs no auth. For a private
// one (or to avoid rate limits) hat uses $HAT_GITHUB_TOKEN, $GITHUB_TOKEN
// or $GH_TOKEN, and otherwise asks gh for a token, preferring the repo
// owner's account so it works whichever gh account is active.
package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	DefaultRepo = "mdeterman/hat"
	maxDownload = 200 << 20
)

// Source is where releases come from.
type Source struct {
	Repo    string // owner/name
	APIBase string // https://api.github.com
	Token   string
	// GHToken looks up a token through gh when Token is empty and the
	// repo answers 404 (private). Nil disables it.
	GHToken func(ctx context.Context, owner string) string
}

// DefaultSource reads HAT_UPDATE_REPO and a token from the environment.
func DefaultSource() *Source {
	return &Source{
		Repo:    envOr("HAT_UPDATE_REPO", DefaultRepo),
		APIBase: "https://api.github.com",
		Token:   firstEnv("HAT_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"),
		GHToken: ghToken,
	}
}

// ghToken asks gh for the owner's token, then the active account's. It
// runs gh with the user's own GH_CONFIG_DIR, not an org hat's.
func ghToken(ctx context.Context, owner string) string {
	if _, err := exec.LookPath("gh"); err != nil {
		return ""
	}
	env := os.Environ()
	if orig, ok := os.LookupEnv("HAT_ORIG_GH_CONFIG_DIR"); ok {
		env = append(env, "GH_CONFIG_DIR="+orig)
	} else if strings.Contains(":"+os.Getenv("HAT_VARS")+":", ":GH_CONFIG_DIR:") {
		env = append(env, "GH_CONFIG_DIR=") // gh treats empty as unset
	}
	for _, args := range [][]string{
		{"auth", "token", "--hostname", "github.com", "--user", owner},
		{"auth", "token", "--hostname", "github.com"},
	} {
		cmd := exec.CommandContext(ctx, "gh", args...)
		cmd.Env = env
		if out, err := cmd.Output(); err == nil {
			if t := strings.TrimSpace(string(out)); t != "" {
				return t
			}
		}
	}
	return ""
}

// Release is the part of GitHub's release JSON that hat reads.
type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url"` // API URL; fetch with Accept: application/octet-stream
}

func (r *Release) asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Latest returns the newest release.
func (s *Source) Latest(ctx context.Context) (*Release, error) {
	return s.release(ctx, "releases/latest")
}

// Tag returns the release for one tag, e.g. v0.2.0.
func (s *Source) Tag(ctx context.Context, tag string) (*Release, error) {
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	return s.release(ctx, "releases/tags/"+tag)
}

func (s *Source) release(ctx context.Context, path string) (*Release, error) {
	body, err := s.get(ctx, s.APIBase+"/repos/"+s.Repo+"/"+path, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	r := &Release{}
	if err := json.Unmarshal(body, r); err != nil || r.TagName == "" {
		return nil, fmt.Errorf("unexpected release response from %s", s.Repo)
	}
	return r, nil
}

var errNotFound = errors.New("not found")

// get fetches url; on a 404 without a token it retries with gh's token,
// since GitHub answers 404 for a private repo.
func (s *Source) get(ctx context.Context, url, accept string) ([]byte, error) {
	body, err := s.fetch(ctx, url, accept)
	if errors.Is(err, errNotFound) && s.Token == "" && s.GHToken != nil {
		owner, _, _ := strings.Cut(s.Repo, "/")
		if t := s.GHToken(ctx, owner); t != "" {
			s.Token = t
			body, err = s.fetch(ctx, url, accept)
		}
	}
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("GET %s: 404 (no release yet, or %s is private: run `gh auth login` or set GITHUB_TOKEN)", url, s.Repo)
	}
	return body, err
}

func (s *Source) fetch(ctx context.Context, url, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	// Asset downloads redirect to a storage host; Go drops the
	// Authorization header when the host changes, as that host requires.
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return io.ReadAll(io.LimitReader(resp.Body, maxDownload))
	case http.StatusNotFound:
		return nil, errNotFound
	default:
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
}

// AssetName is GoReleaser's archive name for a platform. It has no
// version in it, so /releases/latest/download/<name> always works.
func AssetName(goos, goarch string) string {
	return fmt.Sprintf("hat_%s_%s.tar.gz", goos, goarch)
}

// Download fetches this platform's binary from the release and checks it
// against checksums.txt.
func (s *Source) Download(ctx context.Context, r *Release) ([]byte, error) {
	name := AssetName(runtime.GOOS, runtime.GOARCH)
	asset, ok := r.asset(name)
	if !ok {
		return nil, fmt.Errorf("release %s has no %s", r.TagName, name)
	}
	sums, ok := r.asset("checksums.txt")
	if !ok {
		return nil, fmt.Errorf("release %s has no checksums.txt", r.TagName)
	}
	archive, err := s.get(ctx, asset.URL, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	sumData, err := s.get(ctx, sums.URL, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	if err := Verify(sumData, name, archive); err != nil {
		return nil, err
	}
	return Extract(archive, "hat")
}

// Verify checks data's sha256 against name's line in a checksums file.
func Verify(sums []byte, name string, data []byte) error {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			got := sha256.Sum256(data)
			if !strings.EqualFold(hex.EncodeToString(got[:]), f[0]) {
				return fmt.Errorf("checksum mismatch for %s", name)
			}
			return nil
		}
	}
	return fmt.Errorf("checksums.txt has no entry for %s", name)
}

// Extract returns the regular file called name from a .tar.gz.
func Extract(tgz []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("archive has no %s", name)
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == name {
			return io.ReadAll(io.LimitReader(tr, maxDownload))
		}
	}
}

// Executable is the running binary's real path.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// PackageManager names the tool that owns exe, if it isn't hat's to replace.
func PackageManager(exe string) string {
	if strings.Contains(exe, "/Cellar/") || strings.Contains(exe, "/Caskroom/") {
		return "brew upgrade hat"
	}
	return ""
}

// Replace swaps exe for bin atomically (write beside it, then rename).
func Replace(exe string, bin []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".hat-update-*")
	if err != nil {
		return fmt.Errorf("can't write next to %s: %w", exe, err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	if _, err := tmp.Write(bin); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil { //nolint:gosec // it's an executable
		return err
	}
	return os.Rename(tmp.Name(), exe)
}

// Newer reports whether latest is a higher version than current. A
// current that isn't a version (a dev build) is never "older".
func Newer(current, latest string) bool {
	c, l := canon(current), canon(latest)
	if !semver.IsValid(c) || !semver.IsValid(l) {
		return false
	}
	return semver.Compare(l, c) > 0
}

// IsRelease reports whether v is a release version (not a dev build).
func IsRelease(v string) bool { return semver.IsValid(canon(v)) }

func canon(v string) string {
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return v
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}
