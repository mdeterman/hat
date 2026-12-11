package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mdeterman/hat/internal/config"
)

const srcKube = `apiVersion: v1
kind: Config
current-context: acme-dev-eus
clusters:
- name: acme-dev
  cluster: {server: https://dev}
- name: acme-prod
  cluster: {server: https://prod}
- name: gke-u
  cluster: {server: https://u}
users:
- name: dev-user
  user: {token: d}
- name: prod-user
  user: {exec: {command: kubelogin}}
- name: u-user
  user: {token: u}
contexts:
- name: acme-dev-eus
  context: {cluster: acme-dev, user: dev-user, namespace: apps}
- name: acme-prod-eus
  context: {cluster: acme-prod, user: prod-user}
- name: gke_other-x
  context: {cluster: gke-u, user: u-user}
`

func TestKubeSync(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "config")
	if err := os.WriteFile(src, []byte(srcKube), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse([]byte("state_dir: " + tmp + "/state\norgs:\n  acme:\n    kube:\n      contexts: [acme-*, missing]\n      source: " + src + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := NewCtx(cfg, cfg.Find("acme"))
	if errs := c.Prepare(); len(errs) > 0 {
		t.Fatal(errs)
	}
	kc, err := readKube(KubePath(c))
	if err != nil {
		t.Fatal(err)
	}
	if len(kc.Contexts) != 2 || len(kc.Clusters) != 2 || len(kc.Users) != 2 {
		t.Fatalf("got %d contexts %d clusters %d users", len(kc.Contexts), len(kc.Clusters), len(kc.Users))
	}
	if kc.CurrentContext != "acme-dev-eus" {
		t.Errorf("current = %q", kc.CurrentContext)
	}
	data, _ := os.ReadFile(KubePath(c))
	for _, want := range []string{"namespace: apps", "command: kubelogin", "server: https://prod"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("kubeconfig lost %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "gke") {
		t.Error("another org's cluster leaked in")
	}

	// A context chosen in the org shell survives a re-sync.
	switched := strings.Replace(string(data), "current-context: acme-dev-eus", "current-context: acme-prod-eus", 1)
	if err := os.WriteFile(KubePath(c), []byte(switched), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := KubeSync(c)
	if err != nil {
		t.Fatal(err)
	}
	if res.Current != "acme-prod-eus" {
		t.Errorf("re-sync reset current context to %q", res.Current)
	}
	if len(res.Unmatched) != 1 || res.Unmatched[0] != "missing" {
		t.Errorf("unmatched = %v", res.Unmatched)
	}
	if c.Env["KUBECONFIG"] != KubePath(c) {
		t.Errorf("KUBECONFIG = %q", c.Env["KUBECONFIG"])
	}
}
