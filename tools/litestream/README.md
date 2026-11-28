# Litestream build dependencies

This independent Go tool module builds the official Litestream v0.5.18 source
with the audited dependency versions in `go.mod` / `go.sum`. The `tool` directive
keeps the command and its dependency graph managed by normal Go tooling.

Build from this directory, using Go 1.27.4 and the same tags as Docker:

```sh
go mod download
go mod verify
go build -mod=readonly -tags 'osusergo netgo sqlite_omit_load_extension' -ldflags '-s -w -X main.Version=0.5.18' -o ../../.local/bin/litestream github.com/benbjohnson/litestream/cmd/litestream
```

The build package is `github.com/benbjohnson/litestream/cmd/litestream`.
Do not use `go install package@version`: that form ignores this module's
dependency overrides. The CLI version remains `0.5.18` for the existing ops
contract; the dependency lockfiles, binary build information, and final image
digest identify this security rebuild. It is not the upstream prebuilt binary.

Relevant upstream regression tests (external-service tests remain opt-in):

```sh
go test -mod=readonly -v .
go test -mod=readonly -short -tags 'osusergo netgo sqlite_omit_load_extension' github.com/benbjohnson/litestream github.com/benbjohnson/litestream/file github.com/benbjohnson/litestream/s3 github.com/benbjohnson/litestream/cmd/litestream
```

Version selection, vulnerability dispositions, image evidence, and actual R2
regression results are recorded in `docs/reports/security-refresh-2026-11-28.md`
at the repository root. Future upgrades must repeat that verification.
