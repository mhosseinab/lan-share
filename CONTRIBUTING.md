# Contributing

Keep the app small and dependency-free. Prefer straightforward code, clear package boundaries and the Go standard library. Run `gofmt -w *.go`, `go test -race ./...` and `go vet ./...` before opening a pull request. Add regression tests for changes to network policy, filesystem access or upload handling. Do not commit access tokens, personal files or compiled binaries. For security issues, follow SECURITY.md.
