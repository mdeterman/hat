package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// settingsStamp sits beside a settings.json hat wrote. It holds a hash of
// what the file was made from, so hat rewrites it only when your global
// settings or the org's overrides change, and keeps what Claude saved to
// it in between (/fast, /model, plugins).
const settingsStamp = ".hat-settings"

// writeSettings makes dir/settings.json your global settings.json with the
// org's overrides merged over it. With no overrides it removes a file hat
// wrote earlier, so linkShared links the global file back in.
func writeSettings(src, dir string, over map[string]any) error {
	target, stamp := filepath.Join(dir, "settings.json"), filepath.Join(dir, settingsStamp)
	_, serr := os.Stat(stamp)
	generated := serr == nil
	if len(over) == 0 {
		if !generated {
			return nil
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.Remove(stamp)
	}
	globalRaw, err := os.ReadFile(filepath.Join(src, "settings.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	overRaw, err := json.Marshal(over)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(append(append(globalRaw, 0), overRaw...))
	hash := hex.EncodeToString(sum[:])
	info, lerr := os.Lstat(target)
	if lerr == nil && info.Mode().IsRegular() && !generated {
		return errors.New(target + " is your own file: hat won't replace it with the org's settings")
	}
	if old, err := os.ReadFile(stamp); err == nil && string(old) == hash && lerr == nil && info.Mode().IsRegular() {
		return nil // nothing changed since hat wrote it
	}
	merged := map[string]any{}
	if len(globalRaw) > 0 {
		if err := json.Unmarshal(globalRaw, &merged); err != nil {
			return err
		}
	}
	mergeInto(merged, over)
	out, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(target); err != nil {
			return err
		}
	}
	if err := os.WriteFile(target, append(out, '\n'), 0o600); err != nil {
		return err
	}
	return os.WriteFile(stamp, []byte(hash), 0o600) //nolint:gosec // stamp is in hat's own state folder for the org

}

// mergeInto merges src over dst the way Claude Code merges settings
// scopes: objects merge key by key, lists are joined (an entry already
// there isn't added twice, so your own hooks and permissions stay), and
// anything else replaces.
func mergeInto(dst, src map[string]any) {
	for k, v := range src {
		switch sv := v.(type) {
		case map[string]any:
			if dv, ok := dst[k].(map[string]any); ok {
				mergeInto(dv, sv)
				continue
			}
		case []any:
			if dv, ok := dst[k].([]any); ok {
				dst[k] = joinLists(dv, sv)
				continue
			}
		}
		dst[k] = v
	}
}

func joinLists(a, b []any) []any {
	out := append([]any{}, a...)
	seen := map[string]bool{}
	for _, v := range a {
		j, _ := json.Marshal(v)
		seen[string(j)] = true
	}
	for _, v := range b {
		j, _ := json.Marshal(v)
		if !seen[string(j)] {
			out = append(out, v)
			seen[string(j)] = true
		}
	}
	return out
}
