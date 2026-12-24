# Security

KeptBox holds people's files, so a flaw here matters more than in most programs. Reports are
welcome, also about small things.

## Reporting a flaw

**Not in a public issue.** Use "Report a vulnerability" on the repository's Security tab
(GitHub's private reporting).

Say what you did, what happened and what you expected; a request that shows it is the best report.
Please do not test against servers that are not yours.

What you can expect:

- an answer within three days;
- a fix made in private, released with an advisory that names you if you wish;
- no legal steps against anyone who reports in good faith and keeps to their own data and servers.

There is no money for bounties. There is a list of thanks.

## What is covered

The server (`server/`), the web app (`web/`), the Android app (`mobile/`), the files in `deploy/`.
Only the latest release gets fixes until there is a 1.0.

## What has been checked, and by whom

- Each part is attacked by its own tests when it is written, and the server and the vault have had full reviews by those who make
  KeptBox ([docs/reviews](docs/reviews); [how it is made](https://keptbox.github.io/keptbox/about/questions)).
  **An audit by an outside party has not been done yet.** It is on the roadmap.
- The vault's design is in docs/adr/0017-vault.md, 0019 and 0029, for anyone who wants to check it. A cryptographer's eyes on it
  are very welcome.
- What KeptBox is built to withstand, and what it is not, is in
  [docs/threat-model.md](docs/threat-model.md). What went wrong at similar products and where we
  stand on each is in [docs/security-lessons.md](docs/security-lessons.md).

## For those who run a server

Keep it behind HTTPS or a private network such as Tailscale ([how](docs/install.md#3-reaching-it-from-outside)). Turn on two-factor
sign-in for the administrator. Keep a backup somewhere else: files on the same machine are not a
backup. Update when the app says an update is waiting.
