# Codex account management

This glossary distinguishes the work a person wants to continue from the connection they use to reach it.

## Language

**Account**:
One of the owner's independently authorized ChatGPT identities. An account can have access to several workspaces.
_Avoid_: Subscription, workspace

**Desktop account**:
An account the owner groups with other desktop logins. Membership does not indicate which account is signed in to the Desktop application.
_Avoid_: Primary account, protected account

**Account number**:
An account's current position within its group. Desktop numbers start with `d`, such as `d1`. Other accounts use plain numbers, such as `1`.
_Avoid_: Account ID

**Stale account**:
An account whose credentials are confirmed revoked or otherwise unusable and cannot be refreshed. Missing quota data alone says nothing about credential validity.
_Avoid_: Inactive account

**Selected account**:
The account chosen for the next terminal launch. Existing terminals can each be using a different account.
_Avoid_: Active account

**Alias**:
A unique name the owner assigns to an account for display and selection.
_Avoid_: Email address

**Fallback order**:
The owner's ranking of accounts for recommendations when a usage limit interrupts work.
_Avoid_: Rotation schedule

**Handoff**:
A summary of a task's objective, decisions, completed changes, remaining work, and verification results that lets the owner continue in another thread.
_Avoid_: Session transfer

**Checkpoint**:
The last saved state of a task that the owner can use to recover after an interruption.
_Avoid_: Handoff

**Thread**:
A Codex conversation with its history of requests, responses, and actions.
_Avoid_: Session

**SSH remote**:
A computer reached over SSH where Codex runs against files on that computer.
_Avoid_: Remote

**Remote Control**:
The Codex feature that lets a paired device interact with a host through the same ChatGPT account and workspace.
_Avoid_: Remote

**Quota window**:
The period over which a particular usage limit applies. Several windows can apply to the same account at once.
_Avoid_: Token balance
