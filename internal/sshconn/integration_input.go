// Modified for pshell in 2026 under the Apache License, Version 2.0.

package sshconn

// This runs before the cwd encoder temporarily selects LC_ALL=C. It inspects
// the actual interactive environment after user profiles, not an exec channel.
const inputEnvironmentFunction = `__pshell_input_report() {
    [[ -n '__PSHELL_INPUT_TOKEN__' ]] || return 0
    local _pshell_input_now="${LC_ALL-}|${LC_CTYPE-}|${LANG-}"
    local _pshell_input_map _pshell_input_try _pshell_input_count
    if [[ ${_pshell_input_key-} != "$_pshell_input_now" || -z ${_pshell_input_charset-} ]]; then
        _pshell_input_key=$_pshell_input_now
        _pshell_input_charset=unknown
        _pshell_input_locale=
        if command -v locale >/dev/null 2>&1; then
            _pshell_input_map=$(LC_ALL="${LC_ALL-}" LC_CTYPE="${LC_CTYPE-}" LANG="${LANG-}" command locale charmap 2>/dev/null) || _pshell_input_map=
            case $_pshell_input_map in
                UTF-8|UTF8|utf-8|utf8) _pshell_input_charset=utf8 ;;
                '') ;;
                *) _pshell_input_charset=other ;;
            esac
            if [[ $_pshell_input_charset != utf8 ]]; then
                _pshell_input_count=0
                for _pshell_input_try in C.UTF-8 C.utf8 en_US.UTF-8 en_US.utf8 $(command locale -a 2>/dev/null); do
                    (( ++_pshell_input_count ))
                    (( _pshell_input_count <= 64 )) || break
                    case $_pshell_input_try in
                        ''|*[!a-zA-Z0-9_.@-]*) continue ;;
                    esac
                    (( ${#_pshell_input_try} <= 128 )) || continue
                    _pshell_input_map=$(LC_ALL="$_pshell_input_try" command locale charmap 2>/dev/null) || continue
                    case $_pshell_input_map in
                        UTF-8|UTF8|utf-8|utf8) _pshell_input_locale=$_pshell_input_try; break ;;
                    esac
                done
            fi
        fi
    fi
    printf '\033]777;pshell-input;__PSHELL_INPUT_TOKEN__;%s;%s\007' "$_pshell_input_charset" "$_pshell_input_locale"
}
`
