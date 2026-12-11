package shell

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/mdeterman/hat/internal/envx"
)

func TestWriteRoundTripsThroughShell(t *testing.T) {
	var b strings.Builder
	val := `it's "quoted" $HOME ` + "`x`"
	if err := Write(&b, []envx.Change{{Key: "FOO", Value: val}, {Key: "BAR", Unset: true}}); err != nil {
		t.Fatal(err)
	}
	for _, sh := range []string{"sh", "bash", "zsh"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		out, err := exec.Command(sh, "-c", "BAR=1; "+b.String()+`printf %s "$FOO${BAR-unset}"`).Output()
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		if string(out) != val+"unset" {
			t.Errorf("%s: got %q", sh, out)
		}
	}
}

func TestInitScriptsParse(t *testing.T) {
	for _, sh := range Shells {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		code, err := Init(sh)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(sh, "-n", "-c", code).CombinedOutput(); err != nil {
			t.Errorf("%s -n: %v\n%s", sh, err, out)
		}
	}
	if _, err := Init("fish"); err == nil {
		t.Error("want error for unsupported shell")
	}
}
