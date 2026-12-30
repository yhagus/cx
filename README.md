# cx

Switch between Codex accounts without signing out. Works on macOS, Linux, and Windows.

## Features

- **Profiles** — Keep separate logins and reuse your desktop settings, skills, and agents.
- **Quota dashboard** — Compare remaining quota and reset times across accounts with `cx dashboard`.
- **[Automatic fallback](docs/guide.md#automatic-fallback-experimental) (experimental)** — Switch accounts in the same chat after a usage limit, or set a remaining-quota threshold (0–80%) to switch between turns. cx keeps the thread loaded when supported.
- **[Resume or hand off](docs/guide.md#continue-work)** — Reopen a thread from any profile in the current directory, or start a new chat with just a summary.
- **[Project MCP servers](docs/guide.md#project-mcp-servers)** — Load servers from `.mcp.json` after reviewing and approving the file.
- **[Background warm-up](docs/guide.md#background-daemon)** — Optionally refresh quota and warm up standby accounts with `cx start`. Warm-up consumes quota.

**Use only trusted profiles and model providers.** Fallback is on by default. Live switching passes the standby access token to the running Codex server in memory. Both fallback and cross-profile resume share the full chat, including tool results and future updates. cx also copies your desktop `config.toml`, including any secrets in it.

## Quick start

Install the official Codex CLI first and make sure `codex` is on your `PATH`.

**Recommended install via curl**

**macOS and Linux**

```sh
curl -fsSL https://github.com/yhagus/cx/releases/latest/download/install.sh | sh
```

**Windows** (PowerShell 7 with `curl.exe`)

```powershell
curl.exe -fsSL https://github.com/yhagus/cx/releases/latest/download/install.ps1 | Out-String | Invoke-Expression
```

Add `~/.local/bin` to your `PATH`, then run `cx` with your existing Codex login.

## Useful commands

```sh
# Profiles and fallback
cx add work             # Sign in to another account
cx auth                 # Sign in and derive an alias from your email
cx auth --desktop       # Add a login to the desktop group
cx accounts             # Show current group numbers and aliases
cx use 1                # Select the first regular profile
cx use d2               # Select the second desktop profile
cx use work             # Select by alias for future launches
cx delete --stale       # Recheck invalid logins and preview permanent deletion
cx use desktop          # Switch back to your original login
cx up work              # Raise fallback priority one position
cx down work            # Lower it one position
cx fallback threshold   # Show the remaining-quota threshold
cx fallback threshold 10 # Switch at 10% remaining

# Quota
cx dashboard            # Compare accounts interactively
cx quota                # Refresh and print quota for all profiles
cx watch                # Refresh every 15 minutes until stopped

# Continue work
cx resume               # Pick a thread from this directory
cx checkpoint refactor  # Save a summary for the task named refactor
cx recover refactor     # Preview the saved summary
cx handoff refactor     # Start a new chat with that summary

# Background warm-up
cx start                # Start now and at login (uses quota)
cx daemon status        # Check whether the daemon is running
cx quit                 # Stop it and disable startup at login
```

Run `cx doctor` to check your setup or `cx --help` to see all commands.

[Other install options](docs/guide.md#install) · [User guide](docs/guide.md) · [Development](docs/guide.md#development) · [MIT-0 license](LICENSE) · [Third-party notices](THIRD_PARTY_LICENSE)
