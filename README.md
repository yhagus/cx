# cx

A native terminal companion for the official Codex CLI on macOS, Linux and Windows. Supports x86-64 and ARM64. Install Codex separately.

## Install

Choose one method. Run `cx --help` to check the installed version.

### curl

On macOS or Linux, run

```sh
curl -fsSL https://github.com/yhagus/cx/releases/latest/download/install.sh | sh
```

On Windows, use PowerShell 7 with curl.exe

```powershell
curl.exe -fsSL https://github.com/yhagus/cx/releases/latest/download/install.ps1 | Out-String | Invoke-Expression
```

The installer from the latest stable release detects your platform and verifies the binary's SHA-256 digest before replacing cx. It defaults to `~/.local/bin` on Unix and `$HOME\.local\bin` on Windows. Set `CX_BIN_DIR` to override the directory. Add the directory to PATH. Prebuilt binaries have no Apple notarization or Windows publisher signature.

### Go

```sh
go install github.com/yhagus/cx@latest
```

This builds from source with Go 1.26.1 or newer. Add the directory from `go env GOBIN` to PATH. If empty, use the bin directory under `go env GOPATH`.

### npm

```sh
npm install -g https://github.com/yhagus/cx/releases/latest/download/cx-codex.tgz
```

The npm package bundles all six native binaries. A Node.js launcher selects one at runtime. There are no install scripts. Use curl or Go for a standalone executable.

## Update

```sh
cx update --check
cx update
```

The first command checks for a newer stable release. The second downloads the binary for your OS and architecture from GitHub, verifies its size and SHA-256 digest against the release metadata, and replaces the executable you ran. It leaves profiles, configuration, and Codex itself unchanged. The installation directory must be writable.

For npm installations this updates the bundled native executable only. The npm package version and launcher stay unchanged. Reinstall using your original installation method if your current version predates `cx update`.

## First run

```sh
cx doctor
cx add work
cx quota
cx use work
cx run
```

`cx add work` creates the profile and starts Codex sign-in. If sign-in fails or you cancel, retry with `cx login work`. Use `cx use work` to select it for future launches.

The reserved desktop alias points to ~/.codex. New aliases receive their own Codex home under ~/.cx/profiles. Codex handles login and renewal. An alias labels a profile and does not verify the account you choose in the browser. Run cx config and enable show_email to see the signed-in email during a successful refresh. Avoid enabling it in shared terminals or logs.

The dashboard accepts line commands such as up work, down work, use desktop, r and q. Selection applies to future launches only. A recommendation never initiates a switch. With automation disabled on macOS and Linux, cx run replaces the launcher with Codex. On Windows, cx waits for the Codex child process. The default launcher cannot observe an interruption inside that process. Reopen cx to check limits. cx status and cx accounts use cached data only. The optional cx watch process polls every 15 minutes until interrupted. Each refresh starts one temporary Codex app server at a time. No service is installed. Readings become stale after a failure, a reset or 15 minutes.

cx remove work unregisters the profile. cx restore work registers it again. Removal keeps the Codex login and history on disk. New profiles link existing desktop AGENTS.md, skills and agents. If Windows denies symlink creation, cx warns and skips the link. Edits to linked files affect the desktop too. Configure model preferences and MCP servers separately in each profile to avoid copying private settings. Project files are shared through the current directory.

## Background daemon

Run `cx start` once to enable token refresh, quota checks and standby warm-up. The daemon keeps running when you close the dashboard, terminal or Codex and resumes at your next desktop login after a reboot. **Warm-up sends real requests and consumes quota.** The daemon always enables it. The `[warmup].enabled` setting controls foreground `cx run` sessions only.

- `cx daemon status` shows whether the daemon is running and registered for login. Repeating `cx start` reuses the existing daemon.
- `cx` displays the daemon's cached readings. Press `r` for a manual refresh or `q` to close the dashboard and leave the daemon running.
- Type `quit` in the dashboard or run `cx quit` or `cx daemon stop` to stop the daemon and remove its login entry. Existing foreground sessions keep their own settings.

At startup and every 15 minutes, the daemon reloads profiles and preferences, asks Codex to refresh managed login tokens and reads quota for each profile. Codex controls renewal. External authentication and expired sessions may require a separate sign-in. If the selected login cannot be identified, other profiles still refresh and warm-up is skipped. The daemon excludes the selected profile and matching email addresses from warm-up. Check `~/.cx/automation.log` for errors and warm-up results.

The daemon runs as your user through a macOS LaunchAgent, a Linux XDG desktop autostart entry or a Windows Startup folder command. Run `cx start` again if you move the cx executable or change your Codex search path. Chat fallback stays within a supervised Codex session.

## Automatic fallback and warm-up (experimental)

Run `cx run --auto` to enable both features for one terminal session. Use only profiles that may receive the **full contents of the current chat**, including tool results. Warm-up sends real requests and consumes quota. Both features are off by default.

For plain `cx run`, run `cx config` and edit the printed file. Add the sections if missing. Each feature can be enabled independently.

```toml
[fallback]
enabled = true

[warmup]
enabled = true
model = "gpt-6.3-astra"
reasoning_effort = "low"
prompt = "Reply with OK."
```

### Fallback

On a failed turn with Codex's `usageLimitExceeded` error, cx checks other profiles in dashboard order. It skips duplicate emails, failed or stale readings, and exhausted accounts. It keeps the terminal open, resumes the same thread ID on the next eligible account, then sends a new continuation message. The failed turn stays in history. Review any interrupted external actions, since a model may repeat work. A network failure or ordinary rate limit does not trigger a switch. The selected profile for future launches stays unchanged.

This uses a local Unix socket, Codex's `--remote` interface and a hard link to the chat's JSONL file. The profiles must be on the same filesystem. The link persists, so future chat updates are visible in both profiles. Avoid opening the same chat in two sessions at once. Authentication stays separate. Profile-specific integrations can differ and running tools cannot move between servers.

Use a single chat per supervised run. Multiple loaded chats, pending requests, unavailable history, and incompatible resume settings can prevent a switch. If no profile can resume, cx leaves the original connection open. Use the manual handoff below if needed.

### Warm-up

At startup and every 15 minutes while running, cx checks standby accounts for a fresh, completely unused 300-minute window. Weekly availability never triggers a request. An exhausted account is skipped. The active login and aliases with the same email are excluded. A locked record in `~/.cx/accounts.json` limits attempts to one per login until the reported reset, including failed attempts. It stores a hash of the normalized email and the reset time.

Warm-up uses an ephemeral read-only Codex command in a temporary directory with shell and web search disabled. The warm-up model does not change the chat model. Check `~/.cx/automation.log` for results. Account access to the default model and the effect of a warm-up on the reset timer are unverified.

## Continue work

Use cx resume with the original profile selected. For a different profile, write a short non-sensitive summary in the project directory. End input with Ctrl-D on Unix or Ctrl-Z then Enter on Windows.

```sh
cx checkpoint refactor
cx recover refactor
cx handoff refactor
cx forget refactor
```

A checkpoint replaces the previous note for that task in that exact directory. It survives restarts. Only manually saved text is included. Notes are plaintext under ~/.cx/checkpoints. Common secret patterns are rejected, but review the text yourself. A confirmed handoff passes the note as a Codex prompt argument, which may be visible to local process inspection. It starts a new conversation and does not transfer authentication, conversation history or Remote Control.

## Development

Run go test -race ./... and go vet ./... then node build.cjs and node verify.cjs. On Unix, sh smoke.sh also checks local package managers. The latter needs curl, npm, Yarn Classic, pnpm and Bun. The build writes the release binary, installer, npm tarball and SHA-256 digests to dist/. Run cx --licenses to read the bundled third-party notice.

Offline verification with Codex CLI 0.177.4 on macOS covered the terminal connection and resuming a linked test session in a second home. Simulated profiles covered the complete switch. A live cross-account fallback has not been verified. Live verification covered quota retrieval for one account and signed-out isolation with temporary homes. Multiple concurrent authenticated profiles and uninterrupted ChatGPT Remote Control still require a paired-device test. cx never requests pairing changes or desktop logout. Its desktop label does not report pairing health.

## License

You can use, modify, and redistribute cx without attribution under the [MIT No Attribution license (MIT-0)](LICENSE). Keep the [third-party notices](THIRD_PARTY_LICENSE) when redistributing the included dependencies, including in compiled binaries.
