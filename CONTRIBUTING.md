# Contributing

Pull requests and reports of wrong code an agent wrote with these skills are welcome.

- Write for the goichi release in `tests/go.mod`, not for `master`, and check each claim in the source.
- Keep a skill short. Say what an agent gets wrong without it; leave the rest to `go doc`.
- A statement about what goichi does gets a test in `tests/claims_test.go`.
- A name an example leaves to the reader is declared in `supplied` in `tests/examples_test.go`.
- When a skill changes, raise `version` in both `plugin.json` files and add a line to `CHANGELOG.md`.

Before a pull request:

```bash
cd tests
gofmt -l .
go vet ./...
go test ./...
```

Commit messages are short, imperative and capitalised, without a prefix: `Add the session store to goichi-app`.
