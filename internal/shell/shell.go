// Package shell writes the hook that lets hat change the calling
// shell's environment, and the export/unset lines the hook evaluates.
package shell

import (
	"fmt"
	"io"
	"strings"

	"github.com/mdeterman/hat/internal/envx"
)

// EvalFileVar names the file the shell function asks hat to write
// shell code into; the function sources it after hat exits. That keeps
// stdout free for normal output and for the interactive picker.
const EvalFileVar = "HAT_EVAL_FILE"

// Shells lists the shells Init supports.
var Shells = []string{"zsh", "bash"}

const function = `hat() {
  local __hat_f __hat_rc
  __hat_f="$(command mktemp "${TMPDIR:-/tmp}/hat.XXXXXX")" || return 1
  HAT_EVAL_FILE="$__hat_f" command hat "$@"
  __hat_rc=$?
  [ -s "$__hat_f" ] && . "$__hat_f"
  command rm -f "$__hat_f"
  return $__hat_rc
}
`

// zshPrompt is for PROMPT='$(hat_prompt_info)'$PROMPT. Set HAT_PROMPT_TOOLS=1
// to also show the tools the org switched, HAT_PROMPT_ICON to change the 🎩.
const zshPrompt = `hat_prompt_info() {
  [[ -n ${HAT_ORG:-} ]] || return 0
  local tools=""
  [[ ${HAT_PROMPT_TOOLS:-0} == 1 && -n ${HAT_TOOLS:-} ]] && tools="%{%F{8}%}[${HAT_TOOLS}]%{%f%}"
  print -rn -- "%{%F{${HAT_COLOR:-default}}%}${HAT_PROMPT_ICON-🎩 }${HAT_ORG}%{%f%}${tools} "
}
`

const bashPrompt = `hat_prompt_info() {
  [ -n "${HAT_ORG:-}" ] || return 0
  local tools=""
  [ "${HAT_PROMPT_TOOLS:-0}" = 1 ] && [ -n "${HAT_TOOLS:-}" ] && tools="[${HAT_TOOLS}]"
  printf '%s%s%s ' "${HAT_PROMPT_ICON-🎩 }" "$HAT_ORG" "$tools"
}
`

const zshHook = `_hat_chpwd() { eval "$(command hat __auto)"; }
autoload -Uz add-zsh-hook
add-zsh-hook chpwd _hat_chpwd
eval "$(command hat __auto --init)"
# Tab completion (orgs, tools, subcommands), once compinit has run.
if (( $+functions[compdef] )); then
  source <(command hat completion zsh)
  compdef _hat hat
fi
`

const bashHook = `_hat_prompt() {
  [ "$PWD" = "${__HAT_PWD:-}" ] && return
  __HAT_PWD="$PWD"
  eval "$(command hat __auto)"
}
case ";${PROMPT_COMMAND:-};" in
  *";_hat_prompt;"*) ;;
  *) PROMPT_COMMAND="_hat_prompt${PROMPT_COMMAND:+;$PROMPT_COMMAND}" ;;
esac
__HAT_PWD="$PWD"
eval "$(command hat __auto --init)"
# Tab completion (orgs, tools, subcommands).
if type complete >/dev/null 2>&1; then
  source <(command hat completion bash)
fi
`

// Init returns the code for `eval "$(hat init <shell>)"`.
func Init(sh string) (string, error) {
	switch sh {
	case "zsh":
		return function + zshPrompt + zshHook, nil
	case "bash":
		return function + bashPrompt + bashHook, nil
	}
	return "", fmt.Errorf("unsupported shell %q (supported: %s)", sh, strings.Join(Shells, ", "))
}

// Write emits changes as POSIX export/unset lines.
func Write(w io.Writer, changes []envx.Change) error {
	var b strings.Builder
	for _, c := range changes {
		if c.Unset {
			fmt.Fprintf(&b, "unset %s\n", c.Key)
		} else {
			fmt.Fprintf(&b, "export %s=%s\n", c.Key, Quote(c.Value))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Quote single-quotes s for a POSIX shell.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
