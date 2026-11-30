#!/bin/sh
set -eu

code_file="${KCCOLHUB_SETUP_CODE_FILE:-/var/lib/sftpgo/.installation-code}"

if [ "${1:-}" = "setup-code" ]; then
    if [ ! -r "$code_file" ]; then
        printf '%s\n' 'No installation code is available for this instance.' >&2
        exit 1
    fi
    exec cat "$code_file"
fi

if [ "${1:-}" = "sftpgo" ] && [ "${2:-}" = "serve" ] && [ "${KCCOLHUB_PROTECT_SETUP:-false}" = "true" ]; then
    umask 077
    code="$(od -An -N32 -tx1 /dev/urandom | tr -d '[:space:]')"
    if [ "${#code}" -ne 64 ]; then
        printf '%s\n' 'Failed to generate an installation code.' >&2
        exit 1
    fi
    code_tmp="$(mktemp "${code_file}.XXXXXX")"
    printf '%s\n' "$code" > "$code_tmp"
    mv "$code_tmp" "$code_file"
    export SFTPGO_HTTPD__SETUP__INSTALLATION_CODE="$code"
fi

exec "$@"
