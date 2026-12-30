# cx for macOS

One person manages their own ChatGPT accounts through a Go terminal companion to the official Codex installation. The default runs on demand. An optional foreground watcher refreshes quota data every 15 minutes. Codex handles sign-in and renewal.

## Experimental supervised runs

On a usage-limit error, `cx` tries to switch logins in the running Codex server, then retries with empty input. If live switching is unavailable, it attempts to resume the same thread under another registered login. Set `[fallback]` key `threshold_percent` to 1–80 to switch between turns when either quota window reaches that percentage remaining. The default is 0. cx shares the session file across those profiles. Only the background daemon started by `cx start` warms standby accounts. See [automatic fallback](guide.md#automatic-fallback-experimental) and [background warm-up](guide.md#background-daemon) for details.

## Account dashboard

Display a unique user-defined alias for each account. Reveal email addresses only on request. Let the owner reorder accounts in the dashboard and save that order locally.

Opening the dashboard or requesting a refresh updates available quota readings. Show aliases, primary and selected status, plan when available, remaining percentages, reset countdowns, and the last successful refresh. Distinguish stale readings from unavailable readings. Use the [reported quota windows](https://learn.chatgpt.com/docs/app-server) because durations and the number of windows can vary.

Pair configurable colors and thresholds with visible labels. Defaults are available (green, above 20%), low (yellow, 10–20% inclusive), very low (orange, above 0% and below 10%), exhausted (red, 0%), and unknown (gray).

## Interrupted work

Use `cx resume` to reopen any thread from the current directory under the selected account. Use `cx handoff` for a reviewed summary in a new thread. After a crash or restart, offer the most recent saved checkpoint for that task. Checkpoints are local and require no daemon.

When a limit interrupts work, recommend the next available account in the owner's order, prepare a handoff, and wait for confirmation. Keep the primary desktop account connected. Independent terminal sign-in and live readings for inactive accounts still need verification.

## Development environment

Keep the source and design documents in `~/www/apps/cx`. Ship a single executable for Apple Silicon via curl or an npm-compatible tarball for npm, Yarn, pnpm and Bun. No Node runtime is required for cx.

Selecting an account affects only future launches. Every running terminal retains its original identity. Keep the official `codex` command unchanged.

Share project directories, AGENTS.md, skills, custom agents, model preferences, and MCP server definitions. Keep authentication, connector grants, and private thread history separate.

## Local data

Keep editable TOML preferences separate from runtime state and authentication. Dashboard settings include email visibility and warning thresholds. Enable handoff preview and primary account protection by default.

Store handoffs locally outside repositories, grouped by project. Exclude credentials and sensitive values. Preview a handoff before continuing and support deleting individual handoffs. Removing an account from the dashboard preserves its project files and history. Signing out and deleting history are separate actions.

## Commands

Open the dashboard with `cx dashboard` and launch Codex with `cx`. Use `cx accounts`, `cx add`, `cx remove`, `cx quota`, `cx use`, `cx handoff`, and `cx doctor` for individual operations. For shell prompts, `cx status` prints a compact alias and quota summary using only cached data, with no network requests.

## Acceptance checks for the first release

These checks describe intended behavior. See the README for verified coverage and remaining limitations.

- With the desktop paired and two terminals open, selecting a different account leaves the pairing and both running identities unchanged. Block a change that would disrupt Remote Control. Verify isolation before enabling account changes.
- If a refresh fails, show the last reading with its timestamp and a stale label, or unknown if none exists. Exclude both from recommendations. A reset countdown reaching zero alone cannot confirm availability.
- When a fresh reading confirms recovery, restore the account's original priority. Do not interrupt current work. If no account is confirmed available, say so and offer to save progress.
- Confirm that a handoff opens a new thread only after review and that resume reopens the original thread ID, from any registered profile, under the selected account. After a forced exit, offer the latest saved checkpoint for the correct task and identify when it was saved.
- With networking disabled, verify that `cx status` returns from cache alone. Check that removing an alias preserves project files and history.
- Verify that editable settings persist across launches and contain no credentials. Test the installer and package-manager installations on Apple Silicon.
