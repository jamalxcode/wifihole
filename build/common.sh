# Shared by the build scripts. Finds the tools on a Mac or Linux machine.
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WAILS=v2.17.7
export PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:$HOME/.homebrew/bin:$HOME/go/bin"
say() { printf '\n\033[1m%s\033[0m\n' "$*"; }
fail() { printf '\n\033[31m%s\033[0m\n' "$*"; exit 1; }
need_go() {
  command -v go >/dev/null && return
  command -v brew >/dev/null || fail "Go isn't installed. Get it from https://go.dev/dl and run this again."
  say "Installing Go"; brew install go || fail "Couldn't install Go."
}
