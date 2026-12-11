package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/mdeterman/hat/internal/config"
)

// kube gives an org its own kubeconfig holding only its contexts, so
// kubectl, kubectx and helm in that shell can't reach another org's
// clusters. Contexts are copied from a source kubeconfig by `kube sync`.
type kube struct{}

func (kube) Name() string               { return "kube" }
func (kube) Enabled(o *config.Org) bool { return o.Kube != nil }

// KubePath is the org's kubeconfig.
func KubePath(c *Ctx) string { return filepath.Join(c.Dir, "kubeconfig") }

func (kube) Env(c *Ctx) map[string]string {
	return map[string]string{"KUBECONFIG": KubePath(c)}
}

func (kube) Prepare(c *Ctx) error {
	if exists(KubePath(c)) {
		return nil
	}
	_, err := KubeSync(c)
	return err
}

type kubeNamed struct {
	Name string         `yaml:"name"`
	Rest map[string]any `yaml:",inline"`
}

type kubeConfig struct {
	APIVersion     string         `yaml:"apiVersion"`
	Kind           string         `yaml:"kind"`
	Preferences    map[string]any `yaml:"preferences"`
	Clusters       []kubeNamed    `yaml:"clusters"`
	Users          []kubeNamed    `yaml:"users"`
	Contexts       []kubeNamed    `yaml:"contexts"`
	CurrentContext string         `yaml:"current-context"`
}

func readKube(path string) (*kubeConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	kc := &kubeConfig{}
	if err := yaml.Unmarshal(data, kc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return kc, nil
}

func (n kubeNamed) ref(field string) string {
	ctx, _ := n.Rest["context"].(map[string]any)
	s, _ := ctx[field].(string)
	return s
}

// SyncResult reports what KubeSync wrote.
type SyncResult struct {
	Path      string
	Contexts  []string
	Current   string
	Unmatched []string // patterns that matched no context
}

// KubeSync copies the org's contexts (with their clusters and users) from
// the source kubeconfig into the org's file. Entries already in the org's
// file but not in the source (e.g. added by `az aks get-credentials` in an
// org shell) are kept.
func KubeSync(c *Ctx) (*SyncResult, error) {
	k := c.Org.Kube
	src, err := readKube(k.SourcePath())
	if err != nil {
		return nil, err
	}
	dst := KubePath(c)
	out, err := readKube(dst)
	if err != nil {
		out = &kubeConfig{}
	}
	out.APIVersion, out.Kind = "v1", "Config"
	if out.Preferences == nil {
		out.Preferences = map[string]any{}
	}

	res := &SyncResult{Path: dst}
	hit := map[string]bool{}
	clusters, users := map[string]bool{}, map[string]bool{}
	for _, ctx := range src.Contexts {
		for _, pat := range k.Contexts {
			if m, _ := filepath.Match(pat, ctx.Name); m || pat == ctx.Name {
				hit[pat] = true
				res.Contexts = append(res.Contexts, ctx.Name)
				out.Contexts = upsert(out.Contexts, ctx)
				clusters[ctx.ref("cluster")] = true
				users[ctx.ref("user")] = true
				break
			}
		}
	}
	for _, pat := range k.Contexts {
		if !hit[pat] {
			res.Unmatched = append(res.Unmatched, pat)
		}
	}
	if len(res.Contexts) == 0 {
		return res, fmt.Errorf("no context in %s matches %s", k.SourcePath(), strings.Join(k.Contexts, ", "))
	}
	for _, cl := range src.Clusters {
		if clusters[cl.Name] {
			out.Clusters = upsert(out.Clusters, cl)
		}
	}
	for _, u := range src.Users {
		if users[u.Name] {
			out.Users = upsert(out.Users, u)
		}
	}

	valid := func(name string) bool {
		for _, ctx := range out.Contexts {
			if ctx.Name == name {
				return true
			}
		}
		return false
	}
	switch {
	case out.CurrentContext != "" && valid(out.CurrentContext):
	case k.Default != "" && valid(k.Default):
		out.CurrentContext = k.Default
	case valid(src.CurrentContext):
		out.CurrentContext = src.CurrentContext
	default:
		out.CurrentContext = res.Contexts[0]
	}
	res.Current = out.CurrentContext

	data, err := yaml.Marshal(out)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return nil, err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return nil, err
	}
	return res, os.Rename(tmp, dst)
}

func upsert(list []kubeNamed, n kubeNamed) []kubeNamed {
	for i := range list {
		if list[i].Name == n.Name {
			list[i] = n
			return list
		}
	}
	return append(list, n)
}

func (kube) Status(ctx context.Context, c *Ctx) Status {
	kc, err := readKube(KubePath(c))
	if err != nil {
		return fail("no kubeconfig yet — run: hat kube sync %s", c.Org.Name)
	}
	sum := fmt.Sprintf("%s (%d contexts)", kc.CurrentContext, len(kc.Contexts))
	if c.Online {
		if out, err := c.Output(ctx, "kubectl", "--request-timeout=5s", "get", "--raw=/readyz"); err != nil {
			return warn("%s · unreachable: %s", sum, firstLine(out))
		}
		sum += " · reachable"
	}
	return ok("%s", sum)
}

func (kube) Login(ctx context.Context, c *Ctx) error {
	res, err := KubeSync(c)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "  kubeconfig: %s\n  contexts: %s (current %s)\n", res.Path, strings.Join(res.Contexts, ", "), res.Current)
	return nil
}
