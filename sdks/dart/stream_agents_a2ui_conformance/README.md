# A2UI conformance suites

The [A2UI conformance suites](test/upstream/README.md), run against `stream_agents_a2ui`. The suites and their
fixtures are the upstream [a2ui-project/a2ui](https://github.com/a2ui-project/a2ui) ones at commit
`b3ac4298344c6131bc8a64157357f7609fd826e7`, used unchanged. This package holds only those tests, so they stay out of
the published package. It isn't published.

The harness was copied from Stream Chat's Flutter A2UI conformance package (`stream-chat-flutter-ai` at
`01fa8b1f0ad96bc10153a563fc20bdde27df7119`) by `sdks/dart/tool/copy_genui_sources.sh`, with only the package renamed.
Every case the suites hold either runs or is skipped with its reason in `test/a2ui_conformance_skips.dart`.

```bash
flutter test                      # every suite, from this directory
flutter test --tags conformance   # the same, as the suites are tagged
```

The suites go through the adapter in `stream_agents_a2ui`'s `lib/src/core/`, and, for the cases a renderer
never reaches on its own, through its test interface in `lib/src/core/a2ui_test_interface.dart`.

## Why the A2UI package keeps its conformance tests

**Short version:** we don't implement the protocol ourselves, but our renderer is still on the hook for it. The
upstream suites are the cheapest way to prove that, and they've already caught breakage nothing else did.

### What they check here
The Swift (`StreamAgentsA2UI`) and Kotlin (`:a2ui`) renderers implement A2UI by hand, so their conformance tests check
their own engine.

Flutter builds on `a2ui_core`, the A2UI project's own Dart core. So our run checks **our adapter plus the pinned core**
against the spec, through the adapter in `lib/src/core/`, never the core directly. Much of each pass re-tests the core,
and that's expected. What is ours: the version handling, error-code mapping, default catalog, secrets kept out of what
goes to the agent, action events, and how all of that behaves with the exact core release we ship.

### Why they pay off
They are the regression net for core bumps and adapter changes. Moving to `a2ui_core` 0.5.0 alone, they caught:
- the `"1.0"`→`"v1.0"` shim breaking every message (1,032 failures) while the analyzer was clean;
- the new error codes and the catalog's user-activation rule;
- 17 stale "core gap" skips and one stale example skip;
- a new upstream suite (`agent_function_routing`) that would have gone unrun. A guard test now makes every vendored
  suite either run or skipped with a reason.

They also keep the adapter honest if the core is ever replaced (by `a2ui_flutter`'s or our own): the replacement has to
pass the same suite.

### Keeping them cheap
If they ever need slimming, drop the suites that only re-test core internals first (expression parsing, function
evaluation, path resolution); keep the ones that go through what the adapter adds.
