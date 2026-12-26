#!/bin/bash
set -euo pipefail
umask 077
export LC_ALL=C.UTF-8
password=${PSHELL_PASSWORD:-}
unset PSHELL_PASSWORD
validate_password() {
    local LC_ALL=C
    if (( ${#password} < 16 || ${#password} > 72 )) || [[ $password == *[[:cntrl:]]* ]]; then
        echo "Set PSHELL_PASSWORD to 16–72 bytes without control characters." >&2
        exit 1
    fi
}
validate_password
if [[ ! -w /data ]]; then
    echo "/data must be writable by UID 10001." >&2
    exit 1
fi
mkdir -p "$XDG_RUNTIME_DIR"
printf '%s\n' "$password" | htpasswd -iBC 10 -c "$XDG_RUNTIME_DIR/users" pshell
unset password

touch "$XAUTHORITY"
xauth add "$DISPLAY" . "$(mcookie)"
socket="$XDG_RUNTIME_DIR/rfb.sock"
Xtigervnc "$DISPLAY" -geometry 1440x900 -depth 24 -auth "$XAUTHORITY" \
    -nolisten tcp -SecurityTypes None -rfbport -1 -rfbunixpath "$socket" -rfbunixmode 0600 &
for _ in {1..100}; do
    if xdpyinfo >/dev/null 2>&1; then break; fi
    sleep 0.1
done
xdpyinfo >/dev/null
openbox --sm-disable &
dbus-run-session -- pshell &
websockify --unix-target="$socket" 127.0.0.1:6080 &
nginx -c /etc/nginx/pshell.conf -g 'daemon off;' &

# Never leave an unattended blank desktop if a component exits.
wait -n
