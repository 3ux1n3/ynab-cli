# Contributing

Bug reports and small, focused pull requests are welcome. For a larger change, open an issue first so we can agree on the approach.

**Never post real YNAB data, plan ids or access tokens** in issues, tests or screenshots. Use made-up names and amounts.

## Build and test

You need Go 1.26 or newer.

```sh
go build .
gofmt -l .
go vet ./...
go test ./...
```

The tests use a fake server and never contact YNAB. To try edits for real, create a throwaway plan in YNAB and select it with `YNAB_CLI_PLAN`.

[AGENTS.md](AGENTS.md) lists the project's rules and some surprising YNAB API behavior. It applies to people as well as AI tools.

## Releases

Add the version to [CHANGELOG.md](CHANGELOG.md), then push a matching tag such as `v0.2.0`. GitHub Actions tests it and publishes the release.
