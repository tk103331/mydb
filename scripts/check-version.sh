#!/bin/sh
# Checks that the version in mygo.json, the fallback in main.go and the
# current CHANGELOG.md section all agree. CI runs this before tests and the
# release workflow relies on the tag matching mygo.json.
set -eu
cd "$(dirname "$0")/.."

python3 - <<'PY'
import json, os, re, sys

cfg = json.load(open("mygo.json"))
version = str(cfg.get("version", "")).strip()
if not version:
    sys.exit("mygo.json has no version")

main = open("main.go").read()
m = re.search(r'var version = "([^"]+)"', main)
if not m:
    sys.exit("main.go does not declare var version")
if m.group(1) != version:
    sys.exit(f"main.go version {m.group(1)} does not match mygo.json {version}")

if not re.search(rf"^## \[?{re.escape(version)}\]?(\s|$)", open("CHANGELOG.md").read(), re.M):
    sys.exit(f"CHANGELOG.md has no '## {version}' section")

if not cfg.get("updates", {}).get("publicKey"):
    sys.exit("mygo.json has no updates.publicKey; run go tool mygo keygen")
if not cfg.get("updates", {}).get("github"):
    sys.exit("mygo.json has no updates.github repository")

print(f"version {version} is consistent across mygo.json, main.go and CHANGELOG.md")
PY
