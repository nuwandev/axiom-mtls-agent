## What and why

<!-- What changes, and the problem it solves. For anything beyond a small fix, link the issue. -->

## Checks

- [ ] `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass
- [ ] Tests cover the change, including what must be refused
- [ ] Docs and `CHANGELOG.md` are updated if behaviour, settings or files change
- [ ] Linux and Windows still behave the same, or the difference is documented
