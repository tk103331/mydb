#!/bin/sh
# Builds the app with updates.github pointed at this checkout's GitHub
# repository, so a locally built package checks the right release feed (and
# can produce update manifests when MYGO_UPDATER_PRIVATE_KEY is set). The
# repository is taken from MYDB_GITHUB_REPO or the origin remote; mygo.json
# is restored afterwards.
set -eu
cd "$(dirname "$0")/.."

repo="${MYDB_GITHUB_REPO:-}"
if [ -z "$repo" ]; then
  url="$(git remote get-url origin 2>/dev/null || true)"
  case "$url" in
    git@github.com:*) repo="${url#git@github.com:}"; repo="${repo%.git}" ;;
    https://github.com/*) repo="${url#https://github.com/}"; repo="${repo%.git}" ;;
    ssh://git@github.com/*) repo="${url#ssh://git@github.com/}"; repo="${repo%.git}" ;;
  esac
fi
if [ -z "$repo" ]; then
  echo "warning: no origin remote or MYDB_GITHUB_REPO set; building with mygo.json updates.github unchanged" >&2
  go tool mygo build "$@"
  exit $?
fi

backup="$(mktemp)"
cp mygo.json "$backup"
trap 'cp "$backup" mygo.json; rm -f "$backup"' EXIT
python3 - "$repo" <<'PY'
import json, sys
repo = sys.argv[1]
cfg = json.load(open("mygo.json"))
cfg.setdefault("updates", {})["github"] = repo
open("mygo.json", "w").write(json.dumps(cfg, indent=2, ensure_ascii=False) + "\n")
PY
echo "Building with updates.github=$repo" >&2
go tool mygo build "$@"
