# Patched golang.org/x/crypto

This is `golang.org/x/crypto` v0.59.0, reduced to the packages Motty builds
(`ssh`, `ssh/agent`, `ssh/knownhosts` and what they import) with test files and
test data removed. `go.mod` replaces the module with this directory. The
upstream BSD license and patent grant are in `LICENSE` and `PATENTS`.

## Change

`ssh/client_auth.go`: a public key query (the unsigned request that precedes
the signed one) may be answered with `SSH_MSG_USERAUTH_FAILURE` carrying the
partial success flag instead of `SSH_MSG_USERAUTH_PK_OK`. Servers that treat the
key as the first of several factors do this, notably bastion hosts written in Go
on an older `x/crypto` server, which sent a failure for a `PartialSuccessError`
at the query. OpenSSH accepts that answer as the method having succeeded and
continues with the methods the server lists, without signing. Unpatched
`x/crypto` read it as a rejected key, dropped the flag, and ended with "no
supported methods remain" (Motty issue #1226).

`ssh/client_auth_keyquery_test.go` covers it against a scripted server: it fails
on the unpatched client with the error above.

`ssh/knownhosts/knownhosts.go` adds `NewWithHostCertificatePins` for pshell.
It validates a host certificate before looking up its exact pin for addresses
without a configured CA. A configured CA always takes precedence.

## Removal

The key-query change can be dropped once `x/crypto` handles partial success on
that query. The module replacement also supplies pshell's certificate-pin callback.
