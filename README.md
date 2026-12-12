# 🎩 hat

[![ci](https://github.com/mdeterman/hat/actions/workflows/ci.yml/badge.svg)](https://github.com/mdeterman/hat/actions/workflows/ci.yml)

Wear a different hat in every terminal. One command (or just `cd`) switches
your shell to an org: Kubernetes contexts, Claude Code and Codex logins, GitHub
and GitLab accounts, git identity, Azure / GCP / AWS, 1Password, and any
other environment variables.

```console
~ ➜ cd ~/github.com/Acme-Platform/api
hat → acme (claude, kube, github, azure)
🎩 acme (⎈|acme-dev-eus) ➜ api
```

Switching is **per shell**: each terminal can wear a different hat. hat only
sets environment variables that point each tool at the org's own config
(`KUBECONFIG`, `CLAUDE_CONFIG_DIR`, `GH_CONFIG_DIR`, ...). It never rewrites
your global `~/.kube/config`, `~/.claude.json` or `gh` login, so `hat off`
puts back exactly what you had.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/mdeterman/hat/main/install.sh | sh
```

The script installs the latest release for macOS or Linux (amd64 or arm64)
into `~/.local/bin`, after checking it against the release's checksums.
`HAT_VERSION=v0.2.0` picks a version and `HAT_INSTALL_DIR=...` picks the
folder.


Or with Homebrew (macOS or Linux), which updates with `brew upgrade hat`:

```sh
brew install mdeterman/tap/hat
```

Or from source: `go install github.com/mdeterman/hat/cmd/hat@latest`.

Then:

```sh
echo 'eval "$(hat init zsh)"' >> ~/.zshrc   # or bash; also sets up tab completion
hat config init && hat config edit           # describe your orgs
hat doctor                                   # check every login
```

Update in place with `hat update`.

## Use

```sh
hat                     # pick a hat
hat acme                # switch this shell
cd ~/github.com/Acme-Platform/api    # switches on its own
hat login               # log in to whatever isn't, in the current hat
hat login claude        # just one tool
hat login personal gcp  # another hat's tool
hat doctor              # the current hat's logins (--all: every org; --online: hit clusters)
hat exec personal -- kubectl get pods   # one command, no switch
hat kube sync           # re-copy contexts after adding clusters to ~/.kube/config
hat off                 # back to how the shell was
```

Tab completion knows your orgs and each org's tools (`hat login <tab>`).

How the `cd` auto-switch behaves:

- Entering a folder that maps to a different org switches to that org.
- Folders that map to no org leave the current hat alone.
- A manual `hat <org>` stays until you `cd` into another org's folder.
- `HAT_AUTO=0` turns the auto-switch off.

### Config

`~/.config/hat/config.yaml` (`hat config edit`):

```yaml
orgs:
  personal:
    color: green
    dirs: [~/github.com/me]
    claude: { isolated: false }   # your normal ~/.claude login
    github: { user: me }
    git: { email: me@example.com }

  acme:
    description: Acme Corp
    color: blue
    dirs: [~/github.com/Acme-*]   # each path segment may use globs
    claude: { email: me@acme.com }
    kube:
      contexts: [acme-dev-*, acme-prod]
      default: acme-dev-eus
    github: { user: me-acme }
    azure: { tenant: <tenant-id>, subscription: Acme Production }
```

`hat config init` writes a fuller example with every block.

### Prompt

`hat init` defines `hat_prompt_info`, which prints `🎩 <org>` in the org's
color (and nothing when no hat is on). With oh-my-zsh and kube-ps1:

```sh
PROMPT='$(hat_prompt_info)$(kube_ps1)'$PROMPT
```

- `HAT_PROMPT_TOOLS=1` also shows the tools the org switched:
  `🎩 acme[claude,kube,github,azure]`.
- `HAT_PROMPT_ICON` replaces the 🎩 (set it to `""` for none).
- starship can read `$HAT_ORG` directly: `[env_var.HAT_ORG]`.

### Update

```sh
hat update            # latest release: download, verify checksum, replace
hat update --check    # just say whether there's a newer one
hat update --version v0.2.0
```

A private repo is read with `$GITHUB_TOKEN` / `$GH_TOKEN` if set, or else
your `gh` login. Homebrew installs update with `brew upgrade`.

## What each tool does

| block | sets | notes |
|---|---|---|
| `claude` | `CLAUDE_CONFIG_DIR` | Isolated by default: the org gets its own Claude login (`hat login claude`). `CLAUDE.md`, settings, skills, agents, commands, hooks, plugins and projects are symlinked from `~/.claude`, so only the account differs. `isolated: false` uses your normal login. |
| `codex` | `CODEX_HOME` | Same as `claude`, for the Codex CLI: its own login (ChatGPT plan or API key) per org. `config.toml`, `AGENTS.md`, `hooks.json`, rules, skills, plugins and prompts are linked from `~/.codex`; sessions and history stay with the org. |
| `gemini` | `GEMINI_CLI_HOME` | Same again for the Gemini CLI: its own Google login per org, with `settings.json`, `GEMINI.md`, commands and extensions linked from `~/.gemini`. A `GEMINI_API_KEY` in the org's `env` works too. |
| `kube` | `KUBECONFIG` | The org's own kubeconfig, with only its contexts (names or globs) copied from `~/.kube/config`. kubectl, kubectx and helm in that shell can't see other orgs' clusters. |
| `github` | `GH_CONFIG_DIR` | The org's `gh` config, with `user` as the active account. A user already in the `gh` keyring is reused without logging in again. git over HTTPS via `gh auth setup-git` follows it. |
| `gitlab` | `GITLAB_HOST` (+ `GLAB_CONFIG_DIR` if `isolated`) | |
| `git` | `GIT_AUTHOR_*`, `GIT_COMMITTER_*`, `GIT_SSH_COMMAND` | Overrides the repo's own `user.email` too. |
| `azure` | `ARM_TENANT_ID`, `ARM_SUBSCRIPTION_ID` (+ `AZURE_CONFIG_DIR` if `isolated`) | Without isolation, az's subscription is global; `doctor` warns when it's wrong. |
| `gcp` | `CLOUDSDK_ACTIVE_CONFIG_NAME`, `CLOUDSDK_CORE_PROJECT`, `GOOGLE_CLOUD_PROJECT` | Uses gcloud named configurations. |
| `aws` | `AWS_PROFILE`, `AWS_REGION` | |
| `onepassword` | `OP_ACCOUNT` | |
| `env` | anything | Applied last, so it can override the rest. Use it for other AI tools that read keys or endpoints from the environment (`ANTHROPIC_BASE_URL`, `OPENAI_BASE_URL`, `CURSOR_API_KEY`, `OLLAMA_HOST`). |

### Instructions per org

`instructions: acme.md` on an org (relative to the config file, or a full
path) gives its AI tools org-only rules. In each isolated `claude`, `codex` and
`gemini` folder, hat writes `CLAUDE.md`, `AGENTS.md` or `GEMINI.md` as your
global file followed by the org's file, and rewrites it on every switch. So
keep shared rules in `~/.claude/CLAUDE.md` and move client-specific ones
(their cloud tenant, review rules, ticket format) into the org's file. A
shared (`isolated: false`) tool reads only your global file; `doctor` says so.
hat never overwrites a `CLAUDE.md` you put in the org's folder yourself.

### Claude settings per org

`claude.settings` is merged over your `~/.claude/settings.json` in that org's
folder only, the way Claude Code merges its own scopes: objects key by key,
lists joined (your hooks and permissions stay), anything else replaced.

```yaml
acme:
  claude:
    settings:
      model: sonnet
      effortLevel: medium
      hooks:
        PostToolUse:
          - matcher: Write|Edit
            hooks: [{ type: command, command: ~/bin/acme-lint }]
```

hat rewrites the merged file only when your global settings or the org's
`settings` change, so what Claude saves there in between (`/model`, plugins)
is kept until then.

Per-org folders live in `~/.local/share/hat/<org>/`.

## How it works

A child process can't change its parent shell's environment. So
`hat init zsh` defines a shell function, `hat`, which:

1. Runs the binary with `HAT_EVAL_FILE` pointing at a temp file.
2. The binary writes `export` / `unset` lines into that file.
3. The function sources the file.

The `cd` hook works the same way, but evaluates the hidden `hat __auto`
command's output directly.

The shell keeps its own bookkeeping, so nothing is stored on disk:

- `HAT_VARS` lists the variables hat set.
- `HAT_ORIG_<NAME>` saves your value from before hat changed it.

## Development

```sh
mise run check     # everything CI runs: tests, golangci-lint, shellcheck, govulncheck
mise run install   # build into ~/.local/bin
mise run snapshot  # local release build of every platform into dist/
mise run site      # preview the GitHub Pages site (site/) on localhost:8000
```

CI runs tests on Linux and macOS (with the race detector), golangci-lint,
shellcheck, govulncheck (also weekly, for new CVEs) and gitleaks.
Dependabot keeps Go modules and actions current. CodeQL turns on once the
repo is public.

To add a tool, add a provider in `internal/provider` that implements `Env`,
`Prepare`, `Status` and `Login`. Add its config block in `internal/config`,
then register it in `provider.All`.

## Release

Tag `vX.Y.Z` and push the tag. The release workflow runs GoReleaser, which
builds `hat_<os>_<arch>.tar.gz` for darwin and linux (amd64, arm64) plus
`checksums.txt`, and attaches them to a GitHub release. `install.sh` and
`hat update` read that release. GoReleaser also pushes the `hat` cask to
[mdeterman/homebrew-tap](https://github.com/mdeterman/homebrew-tap), using a
deploy key (the `HOMEBREW_TAP_DEPLOY_KEY` secret) that can write only to that
repo.

## License

MIT. See [LICENSE](LICENSE).
