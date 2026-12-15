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

The dashboard accepts line commands such as up work, down work, use desktop, r and q. Selection applies to future launches only. A recommendation never initiates a switch. On macOS and Linux, cx run replaces the launcher with Codex. On Windows, cx waits for the Codex child process. The launcher cannot observe an interruption inside that process. Reopen cx to check limits. cx status and cx accounts use cached data only. The optional cx watch process polls every 15 minutes until interrupted. Each refresh starts one temporary Codex app server at a time. No service is installed. Readings become stale after a failure, a reset or 15 minutes.

cx remove work unregisters the profile. cx restore work registers it again. Removal keeps the Codex login and history on disk. New profiles link existing desktop AGENTS.md, skills and agents. If Windows denies symlink creation, cx warns and skips the link. Edits to linked files affect the desktop too. Configure model preferences and MCP servers separately in each profile to avoid copying private settings. Project files are shared through the current directory.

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

Live verification covered quota retrieval for one account and signed-out isolation with temporary homes. Multiple concurrent authenticated profiles and uninterrupted ChatGPT Remote Control still require a paired-device test. cx never requests pairing changes or desktop logout. Its desktop label does not report pairing health.

## License

You can use, modify, and redistribute cx without attribution under the [MIT No Attribution license (MIT-0)](LICENSE). Keep the [third-party notices](THIRD_PARTY_LICENSE) when redistributing the included dependencies, including in compiled binaries.
