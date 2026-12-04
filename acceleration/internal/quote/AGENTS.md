# internal/quote

Cuts text the router repeats in a message or a log line. `Limit` is the one limit for a value the caller sent, `Value` cuts at it, and `CutAtRune` cuts at any limit without splitting a UTF-8 sequence.

- Cut a value the caller sent with `Value` before it goes into an error (`.claude/skills/go/errors.md`). Do not add a second limit or a second cut function.
- This package imports only the standard library, so any layer can use it.
