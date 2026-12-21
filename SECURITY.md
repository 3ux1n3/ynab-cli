# Security

ynab-cli holds a token that can read and edit your YNAB plans, so please report security problems privately.

Use **Report a vulnerability** on this repository's [Security tab](https://github.com/3ux1n3/ynab-cli/security). If that button is missing, open an issue that only asks for a private contact, without describing the problem.

Never include your access token or real YNAB data in a report. If your token may have leaked, revoke it in YNAB under **Account Settings → Developer Settings**.

Only the latest release gets fixes. This is a hobby project, so replies can take a while.

## What to expect from the design

- The token is stored in the system keychain and sent only to `api.ynab.com`.
- On macOS, other programs running as you may be able to read that keychain item without a prompt.
- Read-only mode limits ynab-cli itself. It does not limit the token.
