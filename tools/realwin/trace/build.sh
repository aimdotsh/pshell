#!/bin/bash
# Build a windows/amd64 pshell with timing probes, WITHOUT touching this checkout or ../viva.
# Both trees are copied to a scratch directory and patched there. Re-run it after either
# repository changes: ../viva moves under you, and a stale copy stops compiling.
#
#   trace/build.sh [OUT.exe]        default OUT: $TMPDIR/pshell-trace.exe
#
# Probes (all inert unless the matching env var names a file):
#   VIVA_TRACE        window thread: key down/char, redraw post/begin/end, paint, Present
#   PSHELL_PUMP_TRACE  output drained by the UI thread, in bytes
#   PSHELL_SHELL_TRACE local shell: bytes read from the pty, writes to it
# Every line starts with milliseconds on one shared clock (epoch microseconds mod 1e9).
set -euo pipefail
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
pshell=$(cd "$here/../../.." && pwd)
viva=${VIVA_DIR:-$pshell/../viva}
out=${1:-${TMPDIR:-/tmp}/pshell-trace.exe}
tmp=${TMPDIR:-/tmp}; tmp=${tmp%/}
scratch=$(mktemp -d "$tmp/pshell-trace.XXXXXX")
trap '[ -n "${KEEP:-}" ] || rm -rf "$scratch"' EXIT

rsync -a --exclude=.git --exclude=.gocache --exclude=.gomodcache --exclude=build --exclude=website \
	--exclude=v42 --exclude=viva --exclude=private "$viva/" "$scratch/viva/"
rsync -a --exclude=.git --exclude=website --exclude=.private --exclude=build --exclude=dist "$pshell/" "$scratch/pshell/"
sed -i.bak "s#=> ../viva#=> $scratch/viva#" "$scratch/pshell/go.mod" && rm "$scratch/pshell/go.mod.bak"

python3 -I "$here/patch.py" "$scratch/viva" "$scratch/pshell"

(cd "$scratch/pshell" && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags=-H=windowsgui -o "$out" ./cmd/pshell)
echo "built $out ($(wc -c <"$out" | tr -d ' ') bytes)"
