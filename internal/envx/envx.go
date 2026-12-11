// Package envx works out which environment variables change when a shell
// moves from one org to another, and restores what the user had before.
//
// The shell carries the bookkeeping itself, so nothing is stored on disk:
//
//	HAT_ORG            the active org
//	HAT_VARS           colon list of the variables hat set
//	HAT_ORIG_<NAME>    a variable's value from before hat set it
package envx

import (
	"os"
	"sort"
	"strings"
)

const (
	OrgKey     = "HAT_ORG"
	VarsKey    = "HAT_VARS"
	OrigPrefix = "HAT_ORIG_"
)

// Change is one export (Unset false) or unset.
type Change struct {
	Key   string
	Value string
	Unset bool
}

// Current is the process environment as a map.
func Current() map[string]string { return ToMap(os.Environ()) }

func ToMap(environ []string) map[string]string {
	m := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

func FromMap(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// Managed lists the variables hat set in this environment.
func Managed(cur map[string]string) []string {
	if cur[VarsKey] == "" {
		return nil
	}
	return strings.Split(cur[VarsKey], ":")
}

// Original is the value a variable had before hat managed it.
func Original(cur map[string]string, key string) (string, bool) {
	if v, ok := cur[OrigPrefix+key]; ok {
		return v, true
	}
	for _, k := range Managed(cur) {
		if k == key {
			return "", false
		}
	}
	v, ok := cur[key]
	return v, ok
}

// Plan returns the changes that take cur to org's target environment.
// A target value of "" means "the user's own value": restore what was
// there before hat, or unset it. org "" switches hat off.
func Plan(cur, target map[string]string, org string) []Change {
	prev := map[string]bool{}
	for _, k := range Managed(cur) {
		prev[k] = true
	}
	keys := map[string]bool{}
	for k := range prev {
		keys[k] = true
	}
	for k := range target {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	var (
		out     []Change
		managed []string
	)
	set := func(k, v string) { out = append(out, Change{Key: k, Value: v}) }
	unset := func(k string) { out = append(out, Change{Key: k, Unset: true}) }

	for _, k := range sorted {
		origKey := OrigPrefix + k
		orig, hasOrig := cur[origKey]
		if v := target[k]; v != "" {
			if !prev[k] && !hasOrig {
				if curV, ok := cur[k]; ok {
					set(origKey, curV)
				}
			}
			set(k, v)
			managed = append(managed, k)
			continue
		}
		if !prev[k] && !hasOrig {
			continue // the user's own value; never ours to change
		}
		if hasOrig {
			set(k, orig)
			unset(origKey)
		} else {
			unset(k)
		}
	}
	if org == "" {
		unset(OrgKey)
		unset(VarsKey)
	} else {
		set(OrgKey, org)
		set(VarsKey, strings.Join(managed, ":"))
	}
	return out
}

// Apply returns cur with the changes made, for running a child process.
func Apply(cur map[string]string, changes []Change) map[string]string {
	out := make(map[string]string, len(cur))
	for k, v := range cur {
		out[k] = v
	}
	for _, c := range changes {
		if c.Unset {
			delete(out, c.Key)
		} else {
			out[c.Key] = c.Value
		}
	}
	return out
}
