# Share thread history per project

Threads were kept with the profile that started them, so `cx resume` showed only the selected profile's chats. The owner works one project at a time across several accounts and expects to reopen any chat from that project directory, whichever account started it.

`cx resume` now lists threads from every registered profile whose working directory matches the current one. Choosing another profile's thread hard-links its session file into the selected profile, the same mechanism fallback uses. Only the chosen thread moves; credentials, connector permissions and Remote Control stay separate, which narrows the history clause of [ADR 0002](0002-keep-desktop-sign-in-independent.md) without changing its sign-in rules.
