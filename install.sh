#!/bin/sh
# Install hat: https://github.com/mdeterman/hat
#
#   curl -fsSL https://raw.githubusercontent.com/mdeterman/hat/main/install.sh | sh
#
# Settings (environment variables):
#   HAT_VERSION      release tag to install, e.g. v0.2.0 (default: latest)
#   HAT_INSTALL_DIR  where to put the binary (default: ~/.local/bin)
#   HAT_REPO         owner/name to install from (default: mdeterman/hat)
#
# The archive is checked against the release's checksums.txt before
# anything is installed. If the public download fails (a private repo),
# the script falls back to `gh release download` with your gh login.
set -eu

REPO="${HAT_REPO:-mdeterman/hat}"
VERSION="${HAT_VERSION:-latest}"
BIN_DIR="${HAT_INSTALL_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*"; }
err() { printf 'hat install: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || err "needs $1"; }

need curl
need tar
need uname

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  darwin | linux) ;;
  *) err "unsupported OS: $os (hat builds for macOS and Linux)" ;;
esac
arch=$(uname -m)
case "$arch" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) err "unsupported CPU: $arch" ;;
esac
asset="hat_${os}_${arch}.tar.gz"

tmp=$(mktemp -d 2>/dev/null || mktemp -d -t hat)
trap 'rm -rf "$tmp"' EXIT INT TERM

if [ "$VERSION" = latest ]; then
  base="https://github.com/$REPO/releases/latest/download"
else
  base="https://github.com/$REPO/releases/download/$VERSION"
fi

say "Downloading hat ($VERSION, $os/$arch)…"
if curl -fsSL -o "$tmp/$asset" "$base/$asset" 2>/dev/null &&
  curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" 2>/dev/null; then
  :
elif command -v gh >/dev/null 2>&1; then
  say "Public download failed; trying gh (private repo)…"
  owner=${REPO%%/*}
  # Prefer the repo owner's gh account, whichever account is active.
  if [ -z "${GH_TOKEN:-}" ]; then
    GH_TOKEN=$(gh auth token --hostname github.com --user "$owner" 2>/dev/null || true)
    [ -n "$GH_TOKEN" ] && export GH_TOKEN
  fi
  tag=""
  [ "$VERSION" != latest ] && tag="$VERSION"
  # shellcheck disable=SC2086 # $tag is empty for the latest release
  gh release download $tag --repo "$REPO" --dir "$tmp" \
    --pattern "$asset" --pattern checksums.txt --clobber ||
    err "couldn't download $asset from $REPO"
else
  err "couldn't download $base/$asset (private repo? install gh and run gh auth login)"
fi

expected=$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/checksums.txt")
[ -n "$expected" ] || err "checksums.txt has no entry for $asset"
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$asset" | awk '{ print $1 }')
else
  actual=$(shasum -a 256 "$tmp/$asset" | awk '{ print $1 }')
fi
[ "$expected" = "$actual" ] || err "checksum mismatch for $asset; not installing"

tar -xzf "$tmp/$asset" -C "$tmp" hat
mkdir -p "$BIN_DIR"
mv -f "$tmp/hat" "$BIN_DIR/hat.new"
chmod 0755 "$BIN_DIR/hat.new"
mv -f "$BIN_DIR/hat.new" "$BIN_DIR/hat"

say ""
say "Installed $("$BIN_DIR/hat" --version) to $BIN_DIR/hat"

case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) say "" && say "Add $BIN_DIR to your PATH:  export PATH=\"$BIN_DIR:\$PATH\"" ;;
esac

shell_name=$(basename "${SHELL:-zsh}")
case "$shell_name" in
  bash) rc=.bashrc ;;
  *) shell_name=zsh rc=.zshrc ;;
esac
say ""
say "Next steps:"
say "  1. Add the shell hook to ~/$rc:"
say "       eval \"\$(hat init $shell_name)\""
say "  2. Create your config and describe your orgs:"
say "       hat config init && hat config edit"
say "  3. Open a new terminal and check everything:"
say "       hat doctor"
say ""
say "Later: hat update"
