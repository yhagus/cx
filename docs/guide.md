# cx user guide

[Back to cx](../README.md)

## Install

Install the official Codex CLI separately and make sure `codex` is on your `PATH`. We recommend the curl installer. After installation, run `cx doctor` to check the executable and selected profile.

### Download a binary

**macOS and Linux**

```sh
curl -fsSL https://github.com/yhagus/cx/releases/latest/download/install.sh | sh
```

**Windows** (PowerShell 7 with `curl.exe`)

```powershell
curl.exe -fsSL https://github.com/yhagus/cx/releases/latest/download/install.ps1 | Out-String | Invoke-Expression
```

The installer from the latest stable release detects your platform and verifies the binary's SHA-256 digest before replacing cx. It defaults to `~/.local/bin` on Unix and `$HOME\.local\bin` on Windows. Set `CX_BIN_DIR` to override the directory. Add the directory to `PATH`. Prebuilt binaries have no Apple notarization or Windows publisher signature.

### Go

```sh
go install github.com/yhagus/cx@latest
```

This builds from source with Go 1.26.1 or newer. Add the directory from `go env GOBIN` to `PATH`. If empty, use the bin directory under `go env GOPATH`.

### npm

```sh
npm install -g https://github.com/yhagus/cx/releases/latest/download/cx-codex.tgz
```

The npm package bundles all six native binaries. A Node.js launcher selects one at runtime. There are no install scripts. Use curl or Go for a standalone executable.

## Quick start

If you already use Codex, run `cx` from your project directory. It starts with the built-in `desktop` profile, which uses your existing `~/.codex` home.

To use a second account, give it a name and sign in through Codex.

```sh
cx add work
cx use work
cx
```

If sign-in is interrupted, retry with `cx login work`. Switch back with `cx use desktop`. Your selection applies to future launches. Running sessions keep their current profile.

## Profiles and quota

Use `cx auth` for a regular profile or `cx auth --desktop` for a desktop profile. Supply an alias with `cx auth work` or `cx auth personal --desktop`. Otherwise cx derives a public alias from the part of your email before `@` and adds a suffix such as `-2` for duplicates. Choose an explicit alias if you want to keep that part of your email private.

The original `desktop` login starts at `d1`. Additional desktop logins have separate Codex homes. Selecting one changes future terminal launches and leaves the Desktop app's login alone.

Run `cx accounts` before using a number. Regular accounts use `1`, `2`, … and desktop accounts use `d1`, `d2`, … in current display order. Numbers can change after reordering or deletion. Use them with `use`, `login`, `up`, `down`, `remove`, and `delete`. For an existing alias that looks like a number, use `cx use --alias d1` or the equivalent with another command. Restore removed profiles by alias.

| Command | What it does |
| --- | --- |
| `cx dashboard` | Open the interactive account list. |
| `cx quota` | Refresh quota for all profiles and print the results. |
| `cx accounts` | List profiles using cached readings. |
| `cx status` | Print a compact, cached summary for a shell prompt. |
| `cx watch` | Refresh every 15 minutes until interrupted. |
| `cx up work` / `cx down work` | Move a profile one position in fallback order. |
| `cx remove work` / `cx restore work` | Hide or restore a profile while keeping its login and history on disk. |
| `cx delete work` | Permanently delete the local profile, including its saved login files and history, even after `cx remove work`. |
| `cx config` | Create the preferences file if needed and print its path. |
| `cx --help` | Show the version and all commands. |

Close sessions using the profile before deleting it. Deletion runs immediately and cannot be undone with `cx restore`. Deleting the original `desktop` runs Codex logout and can disconnect Remote Control. It preserves shared settings, skills and history. Removing or deleting the selected account selects the first remaining profile in fallback order. Both groups can be empty. Run `cx auth` to start again. Run `cx add work` to start fresh with the same alias.

A ⚠ before an alias means Codex reported a permanently expired, reused or revoked refresh token. Use `cx login NAME` to sign in again. `cx delete --stale` checks both groups, lists confirmed failures and asks before deleting them. `--yes` skips confirmation. Unverified failures, missing quota and exhausted limits never qualify. Some Codex versions hide refresh errors, so affected accounts may be skipped.

In the dashboard, type `use work`, `up work`, `down work`, or `restore work` and press Enter. Use `r` to refresh and `q` to close. Recommendations never change your selection.

Opening the dashboard refreshes quota unless the [background daemon](#background-daemon) is running. Each refresh runs up to four temporary Codex app servers concurrently. Quota readings expire after a failed refresh, a quota reset, or 15 minutes.

### What profiles share

Each new profile has its own Codex home under `~/.cx/profiles/`. Codex manages sign-in and token renewal. A profile name is just a label. To check which account you signed in to, set `show_email = true` under `[dashboard]` and refresh. Keep it off in shared terminals and logs.

Profiles use the same project directory. Before launching a secondary profile or switching to it during fallback, cx copies the entire desktop `~/.codex/config.toml` into the profile. This includes MCP server definitions, agent settings, hooks, plugins, model providers and **any secrets written directly in the file**. Keep tokens in environment variables when possible. The first time cx replaces a different config, it keeps the original as `config.toml.before-cx` in that profile. Set shared defaults in the desktop config.

cx shares saved reasoning effort and service tier (Fast or Standard mode) across profiles using the same model. On the first sync after upgrading, cx uses the desktop `service_tier`. After that, the most recently modified profile that changed each setting wins. Changing a desktop setting resets that preference. Changing the desktop model resets both.

cx stores the last observed values in `~/.cx/reasoning-effort.json` and leaves the desktop config untouched. Fallback carries the active chat’s service tier and effort into the resumed chat. Turn overrides do not change the saved defaults.

Codex records hook decisions by file path. When a secondary profile uses the same `hooks.json` file as the desktop, cx can reuse approval hashes from the desktop or another registered profile linked to that file. Existing local decisions take precedence. Codex checks the hashes and can ask again when a hook changes. Separate copies of the file require their own approval.

cx links desktop instructions (`AGENTS.md` and `AGENTS.override.md`), skills, agents, rules, prompts and `hooks.json` into new and existing profiles. Edits to links affect the desktop files. Existing local entries take precedence. Windows may require permission to create symlinks. Codex sign-ins, connector grants and runtime databases remain separate. Some tools may require another sign-in or installation.

## Project MCP servers

Run `cx`, `cx resume` or `cx handoff` to load `mcpServers` from `.mcp.json` in the current directory and its ancestors through the nearest Git root. The closest approved definition wins. Outside Git, discovery continues to the filesystem root.

Review the commands and endpoints before answering `y`. cx remembers each approved path and file digest under `~/.cx/mcp-trust/`. Changed files require fresh approval. Declining or launching without a terminal skips unapproved files. Restart chat to pick up edits. Fallback reuses the session configuration. Login, quota checks and warm-up skip discovery.

Supported transports are stdio (`command`, `args`, `env`, optional `cwd`) and streamable HTTP (static `url` without credentials or query, optional `headers`). Use `${VAR}` or `${VAR:-default}` for environment values. Keep secrets out of URLs. Set `disabled: true` to skip an entry. Files are limited to 1 MiB.

## Continue work

Run `cx resume` from a project directory to list every thread started there, from all registered profiles, newest first. Pick one and cx applies the same quota checks as a new session, even if another profile started the thread. Use `cx resume THREAD_ID` to skip the list. Both forms match the exact directory, excluding parent, child and sibling folders.

Resuming another profile's thread hard-links its session file into the selected profile, as [fallback](#automatic-fallback-experimental) does, so both profiles see future updates. Profiles must be on the same filesystem. Avoid opening the same thread in two sessions at once. Codex's own `/resume` inside a session still lists only threads its profile already knows.

To continue under another profile without sharing the entire history, save a short summary in the project directory.

```sh
cx checkpoint refactor
```

Type your summary, then press Ctrl+D on Unix or Ctrl+Z followed by Enter on Windows. From the same directory, review the note and choose the destination profile.

```sh
cx recover refactor
cx use work
cx handoff refactor
```

After confirmation, cx starts a new conversation with the note as its prompt. Authentication, history, and Remote Control stay with the original session. Delete the note with `cx forget refactor`.

**Keep secrets out of checkpoints.** Notes are plaintext under `~/.cx/checkpoints`. Saving again replaces the note for that task and directory. cx rejects common secret patterns, but the prompt may be visible to local process inspection.

## Automatic fallback (experimental)

Start a chat with plain `cx` to enable automatic switching during the session. The separate `cx resume` and `cx handoff` commands check quota at launch only. Older `[fallback].enabled` and `[warmup].enabled` settings are ignored.

Set the percentage of quota **remaining** in either the five-hour or weekly window.

```sh
cx fallback threshold      # Show the current value
cx fallback threshold 10   # Switch at 10% remaining
cx fallback threshold 0    # Wait until exhaustion
```

The command saves your choice in `~/.cx/config.toml` for new sessions. You can also edit the file directly. For example, `cx fallback threshold 10` writes this setting.

```toml
[fallback]
threshold_percent = 10
```

Use a whole number from 0 through 80. Omitting the setting or using 0 keeps the existing behavior of waiting for exhaustion. With 10, cx looks for a distinct login with more than 10% left in every reported window. The threshold applies at launch and during supervised `cx` chats. Restart cx to pick up a change.

During a chat, cx waits for a successful turn to finish before switching on a low quota reading. It keeps the same thread and waits for your next message. If no standby qualifies, the current account stays in use while it has quota. A long turn can still hit a hard usage limit, in which case the usual continuation behavior applies.

Both groups share one fallback order. Moving a profile across a profile in the other group changes priority even when its displayed number stays the same.

For `cx`, `cx resume`, and `cx handoff`, a fully used quota window blocks the profile until its own reset or a newer successful reading shows recovery. This holds even after 15 minutes, a failed refresh, or a reset in the other window. Without a known limit, cx keeps the selected profile.

If the selected profile is blocked, cx saves the first distinct login with fresh availability in priority order. If none is available from cache, cx checks other eligible profiles live and stops if it cannot verify one. When the daemon is offline, plain `cx` also refreshes quota in the background during startup for multiple profiles.

On a failed turn with Codex's `usageLimitExceeded` error, cx checks other profiles in priority order. It skips duplicate emails, failed or stale readings, and exhausted accounts. After switching, cx starts another turn with empty input. The model receives the conversation and prior tool results without an extra user message. The failed turn stays in history. Review interrupted external actions because the model may repeat work. Network errors and ordinary rate limits do not trigger a switch.

### How live switching works

When the current thread is the only one loaded, cx tries to change the ChatGPT login inside the running Codex app-server. It verifies the new email, workspace and thread before continuing. The terminal stays open and the saved profile selection stays unchanged. A request already in flight cannot move to another account.

The running server keeps its original Codex home, local settings and tools. **Use trusted profiles and model providers.** The standby account's access token passes through cx in memory to that server. Codex manages the saved credentials in each profile. On a refresh request, cx asks Codex to renew the active profile's login and checks that the identity and workspace still match. After a live switch, manage sign-ins outside the chat with `cx login NAME` to avoid changing the original profile.

If live switching is unavailable, another thread is loaded, or verification fails, cx tries to resume the same thread on a new app-server under the standby profile. Running tools cannot move between servers. If no standby works, cx keeps the original connection open unless a login change left the account uncertain. In that case it closes the connection to avoid sending requests under the wrong account.

Both paths use Codex's `--remote` interface over a local Unix socket and hard-link the chat's JSONL file. The profiles must be on the same filesystem. The link persists, so future updates are visible in both profiles. Avoid opening the same chat twice. After `/new` or `/resume`, fallback follows the chat on screen. Pending requests, unavailable history and incompatible resume settings can prevent a switch. You can still [hand off a summary](#continue-work).

## Background daemon

**The daemon always enables warm-up, which sends real requests and consumes quota.**

- `cx start` starts the daemon and registers it to run at desktop login. It keeps running after you close the dashboard, terminal or Codex.
- `cx daemon status` shows whether the daemon is running and registered for login. Repeating `cx start` reuses the existing daemon.
- `cx dashboard` displays the daemon's cached readings. Press `r` for a manual refresh or `q` to close the dashboard and leave the daemon running.
- Type `quit` in the dashboard or run `cx quit` or `cx daemon stop` to stop the daemon and remove its login entry. Stopping the daemon leaves chat fallback running.

At startup and every 15 minutes, the daemon reloads profiles and preferences, asks Codex to refresh managed login tokens and reads quota for each profile. Codex controls renewal. External authentication and expired sessions may require a separate sign-in. If the selected login cannot be identified, other profiles still refresh and warm-up is skipped. The daemon excludes the selected profile and matching email addresses from warm-up. Check `~/.cx/automation.log` for errors and warm-up results.

The daemon runs as your user through a macOS LaunchAgent, a Linux XDG desktop autostart entry or a Windows Startup folder command. Run `cx start` again if you move the cx executable or change your Codex search path.

### Warm-up

At startup and every 15 minutes while running, the daemon checks standby accounts for a fresh, completely unused 300-minute window. Weekly availability never triggers a request. An exhausted account is skipped. The selected login and aliases with the same email are excluded. A locked record in `~/.cx/accounts.json` limits attempts to one per login until the reported reset, including failed attempts. It stores a hash of the normalized email and the reset time.

Warm-up uses an ephemeral read-only Codex command in a temporary directory with shell and web search disabled. The warm-up model does not change the chat model. Check `~/.cx/automation.log` for results. Account access to the default model and the effect of a warm-up on the reset timer are unverified.

To customize the daemon’s warm-up request, run `cx config` and edit the `[warmup]` section in the file it prints.

```toml
[warmup]
model = "gpt-6.3-astra"
reasoning_effort = "low"
prompt = "Reply with OK."
```

## Update

Interactive `cx` checks GitHub for a newer stable version alongside startup quota checks. The lookup has a 1.5-second timeout. If it fails or there is no compatible update, startup continues silently. Other commands and noninteractive launches skip the automatic check.

- **Yes** or Enter downloads and verifies the offered version. The next launch uses it.
- **No** skips this time.
- **Never** disables future startup checks. Remove `~/.cx/skip-startup-updates` to enable them again.

Manual updates remain available with either command below.

```sh
cx update --check
cx update
```

The first command checks for a newer stable release. The second downloads the binary for your OS and architecture from GitHub, verifies its size and SHA-256 digest against the release metadata, and replaces the executable you ran. It leaves profiles, configuration, and Codex itself unchanged. The installation directory must be writable.

For npm installations this updates the bundled native executable only. The npm package version and launcher stay unchanged. Reinstall using your original installation method if your current version predates `cx update`.

## Development

The root `main.go` embeds the license notices and starts the CLI.

- `internal/cli` handles commands, profiles, interactive prompts, and session supervision.
- `internal/mcp` discovers project configuration, checks approval, and launches trusted stdio servers.
- `internal/platform` handles file locking and process startup on Unix and Windows.
- `internal/preferences` loads and validates cx preferences and updates the fallback threshold in `config.toml`.
- `internal/privatefile` writes settings, account data, and trust markers through private temporary files.
- `packaging/targets.cjs` maps the hosts listed in `package.json` to Go targets, binary filenames, and installer selectors. The npm launcher in `packaging/npm/` and the release build use the same mapping.
- `scripts/build/` builds the binaries and fills the standalone templates in `packaging/installers/` with filenames and checksums.
- `scripts/verify/` checks generated installers and runs the same CLI checks through native, npm, and Go installs. Its `testdata/` directory contains the Codex stub.

Tests live alongside the code they exercise.

```sh
go test -race ./...
go vet ./...
node scripts/build/build.cjs
node scripts/verify/verify.cjs
```

The build writes binaries, installers, the npm tarball, and SHA-256 digests to `dist/`. On Unix, run `sh scripts/verify/smoke.sh` for additional package manager checks. It requires curl, npm, Yarn Classic, pnpm, and Bun.

### Verification limits

Offline tests with Codex CLI 0.177.4 on macOS covered the terminal connection and resuming a linked thread in a second home. An offline test with Codex CLI 0.180.0, synthetic logins and a local model endpoint covered a live switch after a simulated usage limit. The new account received the original request and the completed tool result. Live tests covered quota retrieval for one account and signed-out isolation with temporary homes.

Live cross-account fallback, concurrent authenticated profiles, and uninterrupted ChatGPT Remote Control remain unverified. Explicitly deleting the original desktop login requests logout. The `desktop` label does not indicate pairing health.

## License

You can use, modify, and redistribute cx without attribution under the [MIT No Attribution license (MIT-0)](../LICENSE). Keep the [third-party notices](../THIRD_PARTY_LICENSE) when redistributing the included dependencies, including in compiled binaries. Run `cx --licenses` to read the bundled notices.
