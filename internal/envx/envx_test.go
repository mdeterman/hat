package envx

import (
	"reflect"
	"testing"
)

func TestRoundTripRestoresUserValues(t *testing.T) {
	start := map[string]string{"KUBECONFIG": "/mine", "PATH": "/bin"}

	a := Apply(start, Plan(start, map[string]string{
		"KUBECONFIG":        "/a/kube",
		"GH_CONFIG_DIR":     "/a/gh",
		"CLAUDE_CONFIG_DIR": "", // "use your own": untouched
	}, "a"))
	if a["KUBECONFIG"] != "/a/kube" || a["GH_CONFIG_DIR"] != "/a/gh" {
		t.Fatalf("after a: %v", a)
	}
	if a[OrigPrefix+"KUBECONFIG"] != "/mine" {
		t.Fatalf("original not saved: %v", a)
	}
	if _, ok := a["CLAUDE_CONFIG_DIR"]; ok {
		t.Fatal("CLAUDE_CONFIG_DIR should stay unset")
	}

	b := Apply(a, Plan(a, map[string]string{"KUBECONFIG": "/b/kube"}, "b"))
	if b["KUBECONFIG"] != "/b/kube" || b[OrigPrefix+"KUBECONFIG"] != "/mine" {
		t.Fatalf("after b: %v", b)
	}
	if _, ok := b["GH_CONFIG_DIR"]; ok {
		t.Fatal("GH_CONFIG_DIR from a should be gone in b")
	}
	if b[OrgKey] != "b" || b[VarsKey] != "KUBECONFIG" {
		t.Fatalf("bookkeeping: %v", b)
	}

	off := Apply(b, Plan(b, nil, ""))
	if !reflect.DeepEqual(off, start) {
		t.Fatalf("off = %v, want %v", off, start)
	}
}

func TestEmptyTargetRestoresAfterOverride(t *testing.T) {
	start := map[string]string{"CLAUDE_CONFIG_DIR": "/user"}
	a := Apply(start, Plan(start, map[string]string{"CLAUDE_CONFIG_DIR": "/a"}, "a"))
	b := Apply(a, Plan(a, map[string]string{"CLAUDE_CONFIG_DIR": ""}, "b"))
	if b["CLAUDE_CONFIG_DIR"] != "/user" {
		t.Fatalf("got %q, want the user's /user back", b["CLAUDE_CONFIG_DIR"])
	}
	if v, ok := Original(b, "CLAUDE_CONFIG_DIR"); !ok || v != "/user" {
		t.Fatalf("Original = %q %v", v, ok)
	}
}
