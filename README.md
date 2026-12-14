# cx

A small Go companion for the official Codex CLI on Apple Silicon Macs. A package manager can install the binary. Running it requires no JavaScript runtime. Install Codex separately.

## Install

Choose one method on macOS with Apple Silicon. Install the official Codex CLI separately.

### curl

```sh
curl -fsSL https://github.com/yhagus/cx/releases/latest/download/install.sh | sh
```

The latest stable GitHub release includes an installer pinned to that release's binary and SHA-256 digest. It replaces `cx` in `~/.local/bin` by default. To change the directory, replace `| sh` with `| CX_BIN_DIR=/your/path sh`. Make sure the directory is on your PATH.

### Go

```sh
go install github.com/yhagus/cx@latest
```

This builds from source with Go 1.26.1 or newer. Add the directory from `go env GOBIN` to your PATH. If empty, use `$(go env GOPATH)/bin`.

### npm

```sh
npm install -g https://github.com/yhagus/cx/releases/latest/download/cx-codex-macos.tgz
```

The package contains the same native binary as the curl installer. It has no install scripts or runtime dependencies.

Run `cx --help` to check the installed version. The prebuilt binary is not notarized by Apple.

## First run

```sh
cx doctor
cx add work
cx login work
cx quota
cx use work
cx run
```

The reserved desktop alias points to ~/.codex. New aliases receive their own Codex home under ~/.cx/profiles. Codex handles login and renewal. An alias labels a profile and does not verify the account you choose in the browser. Run cx config and enable show_email to see the signed-in email during a successful refresh. Avoid enabling it in shared terminals or logs.

The dashboard accepts line commands such as up work, down work, use desktop, r and q. Selection applies to future launches only. A recommendation never initiates a switch. cx run replaces the launcher with Codex. The launcher cannot observe an interruption inside that process. Reopen cx to check limits. cx status and cx accounts use cached data only. The optional cx watch process polls every 15 minutes until interrupted. Each refresh starts one temporary Codex app server at a time. No service is installed. Readings become stale after a failure, a reset or 15 minutes.

cx remove work unregisters the profile. cx restore work registers it again. Removal keeps the Codex login and history on disk. New profiles link existing desktop AGENTS.md, skills and agents. Edits to linked files affect the desktop too. Configure model preferences and MCP servers separately in each profile to avoid copying private settings. Project files are shared through the current directory.

## Continue work

Use cx resume with the original profile selected. For a different profile, write a short non-sensitive summary in the project directory. End input with Ctrl-D.

```sh
cx checkpoint refactor
cx recover refactor
cx handoff refactor
cx forget refactor
```

A checkpoint replaces the previous note for that task in that exact directory. It survives restarts. Only manually saved text is included. Notes are plaintext under ~/.cx/checkpoints. Common secret patterns are rejected, but review the text yourself. A confirmed handoff passes the note as a Codex prompt argument, which may be visible to local process inspection. It starts a new conversation and does not transfer authentication, conversation history or Remote Control.

## Development

Run go test -race ./... and go vet ./... then sh build.sh and sh smoke.sh. The latter needs curl, npm, Yarn Classic, pnpm and Bun. The build writes the release binary, installer, npm tarball and SHA-256 digests to dist/. Run cx --licenses to read the bundled third-party notice.

Live verification covered quota retrieval for one account and signed-out isolation with temporary homes. Multiple concurrent authenticated profiles and uninterrupted ChatGPT Remote Control still require a paired-device test. cx never requests pairing changes or desktop logout. Its desktop label does not report pairing health.

## License

You can use, modify, and redistribute cx without attribution under the [MIT No Attribution license (MIT-0)](LICENSE). The TOML dependency has its own [MIT notice](THIRD_PARTY_LICENSE). Keep that notice when redistributing the dependency, including in compiled binaries.
