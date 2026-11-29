# Third-party patches

## `third_party/golang.org/x/crypto`

The root `go.mod` replaces `golang.org/x/crypto` with this local module so pshell can carry its SSH compatibility changes.

For an upgrade, record the upstream tag and the SSH fixes reapplied to it. Review any upstream security advisories covered by the update. Run `go test ./ssh -count=1` inside the local module and run pshell's SSH compatibility tests before merging.
