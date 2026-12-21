# Working on ynab-cli

- This repository is public. Never commit real YNAB data, plan ids, tokens or personal email addresses. Test fixtures are made up.
- `go vet ./... && go test -race ./...` must pass. Unit tests use a fake server and never reach YNAB.
- Test edits against YNAB only on a throwaway plan, selected by id through `YNAB_CLI_PLAN`.
- Money is `int64` milliunits everywhere. Never use floats.
- Every edit goes through `app.run`, which previews unless `--yes` is given, and `app.openForEdit`, which honors read-only mode. The client blocks edits in read-only mode as well.
- Never retry an edit automatically.
- Strings from YNAB pass through `clean` before they reach the terminal.
- No MCP server: YNAB has an official one, and its API terms forbid duplicating its products.

## YNAB API behavior that is easy to miss

- `internal` is true on the category groups every new plan starts with (Needs, Wants, Bills). Only the flag on the category itself is reliable.
- Transfers and tracking-account transactions have a null `category_id` but the category name "Uncategorized".
- Updating a transaction keeps fields you leave out. Updating a scheduled transaction needs the account and date, so the CLI sends every field.
