#!/usr/bin/env bash
# Source this on the Windows dev machine (Git Bash) to put the user-local toolchain on PATH:
#   source scripts/dev-env.sh
# Paths can be overridden with HOOKLINE_SDK and HOOKLINE_MINGW.
SDK="${HOOKLINE_SDK:-$HOME/sdk}"
MINGW="${HOOKLINE_MINGW:-/c/Users/Public/hookline-tools/mingw64}"
export PATH="$MINGW/bin:$SDK/go1.27.5/bin:$SDK/bin:$SDK/pgsql18/bin:${APPDATA:+$(cygpath -u "$APPDATA")/npm}:$PATH"
export CGO_ENABLED=1
export PGDATA="${PGDATA:-$LOCALAPPDATA/hookline-dev/pgdata}"
echo "go: $(go version 2>/dev/null) | psql: $(psql --version 2>/dev/null) | gcc: $(gcc --version 2>/dev/null | head -1)"
