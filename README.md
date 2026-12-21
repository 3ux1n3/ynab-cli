# CLI for YNAB

Read and edit your [YNAB](https://www.ynab.com) plans from the terminal. Edits are previews until you say otherwise.

[![CI](https://github.com/3ux1n3/ynab-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/3ux1n3/ynab-cli/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

```console
$ ynab-cli report spending --by group
Spending from 2026-12-01 to 2026-12-21

group   Spent  Transactions
Wants  $65.00             2
Needs  $10.00             2
---------------------------
Total  $75.00             4
```

This is an unofficial hobby project, not made or supported by YNAB. For AI assistants, YNAB offers its own [MCP server](https://support.ynab.com/en_us/mcp-S1wvNaXAMe).

## Install

With [Go](https://go.dev/dl/) 1.26 or newer:

```sh
go install github.com/3ux1n3/ynab-cli@latest
```

This puts `ynab-cli` in `$(go env GOPATH)/bin`, which needs to be on your `PATH`. Run the same command again to update.

It was built and tested on macOS. The automated tests also pass on Linux and Windows, but signing in has not been tried there. On Linux, the keychain needs a Secret Service provider such as GNOME Keyring. Without one, set `YNAB_CLI_TOKEN`.

## Sign in

1. In YNAB on the web, open **Account Settings → Developer Settings** and create a personal access token.
2. Run `ynab-cli auth login` and paste it. It is not shown as you type.
3. Pick a default plan:

```sh
ynab-cli plans
ynab-cli plans use "My Plan"
```

The token is saved in your system keychain. It can edit every plan you own, so treat it like a password. `ynab-cli auth logout` removes it from this computer, and revoking it in YNAB cancels it everywhere.

## Read

```sh
ynab-cli accounts
ynab-cli categories --month 2026-11
ynab-cli months
ynab-cli payees --search coffee
ynab-cli tx list --since 2026-12-01 --category Groceries
ynab-cli scheduled list
ynab-cli report spending --by payee --since 2026-07-01
```

`tx` is short for `transactions`. Names ignore case and leading emoji, so `Groceries` finds `🛒 Groceries`. If two categories share a name, use `Group/Name` or an id.

## Edit

Every edit shows what would change and stops there. Add `--yes` to apply it.

```sh
ynab-cli tx add --account Checking --outflow 42.50 --payee "Corner Store" --category Groceries
ynab-cli tx add --account Checking --outflow 200 --transfer-to Savings --yes
ynab-cli tx update <id> --category "Dining out" --approve --yes
ynab-cli tx delete <id> --yes
ynab-cli scheduled add --account Checking --outflow 15 --payee Netflix --date 2027-01-05 --repeats monthly --yes
ynab-cli categories assign Groceries --amount 500 --yes
ynab-cli categories assign Groceries --add -50 --yes
```

New transactions wait for your approval in YNAB unless you add `--approve`. Failed edits are never retried, so a lost connection cannot add something twice.

### Read-only mode

```sh
ynab-cli read-only on
```

This refuses every edit until you turn it off. For one shell or project, set `YNAB_CLI_READ_ONLY=1` instead. It is a guardrail in this program, not a lock on the token: another program with the token can still edit your plans.

## Scripts and AI tools

Add `--json` to any reading, reporting or editing command. Amounts are exact decimal strings in the plan's currency, which is included in the output. Negative amounts leave the account. In the spending report, positive amounts are money spent. Errors go to standard error as plain text, with exit code 1.

Anything you let an AI tool read is sent to that tool's provider.

| Variable | Purpose |
| --- | --- |
| `YNAB_CLI_TOKEN` | Token to use instead of the one in the keychain |
| `YNAB_CLI_PLAN` | Plan name or id to use instead of the default |
| `YNAB_CLI_READ_ONLY` | Set to `1` to refuse every edit |

## Limits

- YNAB allows 200 requests per hour for each token. Most commands use two to four.
- Creating split transactions, and editing payees, targets and accounts, are not supported yet.
- YNAB's API cannot change the amount, date or category of a transaction that is already split.

## Privacy

The CLI talks only to `api.ynab.com`. It has no analytics and keeps no copy of your YNAB data. Its settings file holds your default plan's name and id, and whether read-only mode is on.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Please report security problems privately, as described in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)

---

We are not affiliated, associated, or in any way officially connected with YNAB or any of its subsidiaries or affiliates. The official YNAB website can be found at https://www.ynab.com. The names YNAB and You Need A Budget, as well as related names, tradenames, marks, trademarks, emblems, and images are registered trademarks of YNAB.
