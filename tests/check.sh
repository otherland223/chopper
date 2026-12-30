#!/bin/bash
# All checks, a few seconds. Usage: tests/check.sh
cd "$(dirname "$0")/.." || exit 1
bad=0; tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
say() { if "${@:2}" > "$tmp/out" 2>&1; then echo "ok    $1"; else echo "WRONG $1"; cat "$tmp/out"; bad=1; fi; }
files() { git ls-files -co --exclude-standard; }
format() { local f; f=$(gofmt -l .) && [ -z "$f" ] || { echo "$f"; return 1; }; }
version() {
  local v; v=$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go)
  [ -n "$v" ] && grep -m1 '^## ' CHANGELOG.md | grep -qF "## $v," || { echo "main.go says '$v', CHANGELOG.md starts with another version"; return 1; }
}
links() {
  local r=0 p l
  for p in README.md SECURITY.md CHANGELOG.md; do
    while read -r l; do
      case $l in ''|http*) ;; *) [ -e "$l" ] || { echo "$p: $l does not exist"; r=1; } ;; esac
    done < <(grep -oE '\]\([^)#]+' "$p" | cut -c3-; grep -oE '(src|srcset)="[^"]+"' "$p" | cut -d'"' -f2)
  done; return $r
}
prose() { ! grep -nE '—|;' README.md SECURITY.md CHANGELOG.md docs/requirements/*.md docs/requirements/*.sdoc; }
private() {      # words that must not be published, one pattern a line, only on the computer of the maintainer
  local list; list=$(git rev-parse --git-path info/private-words)
  [ -s "$list" ] || { echo "no list here, nothing was compared"; return 0; }
  # the public account name contains one of the words, so it is taken out first
  ! files | while read -r f; do sed 's/otherland223//g' "$f" | grep -aniEf "$list" --label="$f" -H; done | grep .
}
demo() {         # the program reads the invented sessions and cuts one
  python3 demo/make.py "$tmp/demo" && go build -o "$tmp/chopper" . || return 1
  export CLAUDE_CONFIG_DIR="$tmp/demo"
  local id; id=$("$tmp/chopper" list | awk '/Discount/ {print $1}')
  "$tmp/chopper" cut "$id" --turns 3,4 --outputs 1 | grep -q 'claude --resume' && [ "$("$tmp/chopper" list | wc -l)" = 6 ]
}
say "Go: format" format
say "Go: known mistakes" go vet ./...
say "Go: tests" go test ./...
say "the program with invented sessions" demo
say "JavaScript can be read" node --check internal/web/static/app.js
say "requirements have code and tests" python3 tests/trace.py
say "one version everywhere" version
say "links" links
say "no long dashes or semicolons in texts" prose
say "no private words" private
exit $bad
