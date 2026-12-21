# ADR-0006: Go Code Carries No Comments

## Status

Accepted

## Context

On 2026-12-17 the Go files on main held 6,098 comment groups: 3,349 in production code and 2,749 in tests. 82% of them said what the code does, in words that the name or the next line already gave. 145 said that 2 places must stay in step, and some of those were already wrong: 2 e2e comments gave a mock's delay as 0.2 s where the script sleeps 0.05 s. Nothing compiles or tests a comment, so nothing reports the day it stops being true.

Argonaut is an application. Nothing imports its packages, so a Go doc comment has no API reader to serve.

ADR-0005 asks for a comment on every `time.Sleep` that stays in an e2e test.

## Decision

### Rule 1: Go code carries no comments. The meaning goes into the code.

| The comment says | It becomes |
|---|---|
| what a function, type, variable or field is or does | a name that says so; this includes doc comments, also on exported names |
| what the next lines do | a function or a variable with that name |
| how the code behaves in a special case | a test with that name |
| why the code is the way it is | a test that fails when someone changes it, named after the reason; a long reason is an ADR |
| that this code must match other code | one piece of code; where that cannot be done, a test that fails when the two drift apart |
| TODO | an issue |

### Rule 2: 3 kinds of comment may stay.

1. A tool directive: `//go:build`, `//go:embed`, `//go:generate`, and a suppression that names its check and gives a reason.
2. A licence notice of third-party code, above the `package` clause.
3. A why-comment, written `// why: ...`, at most 4 lines, and only when no name and no test in this repository can carry the reason and a maintainer would likely break the code without it. In practice: a fact about something outside the repository (an Argo CD version, a terminal, the OS, a dependency), or a hazard that no deterministic test catches (a race, a lock order).

### Rule 3: An e2e sleep carries its reason in a name.

This replaces the last Consequences bullet of [ADR-0005](./0005-reliable-fast-e2e-tests.md). Every `time.Sleep` that stays in `e2e/*_test.go` takes a named duration, or sits in a named helper, whose name says why a poll won't work, for example `time.Sleep(longEnoughToShowNoModal)`. A reviewer's grep for `time.Sleep(` still shows the reason, now in the name. The rest of ADR-0005 stands.

## Consequences

- A name that needs a sentence is a sign to extract a helper or to write a test, not to write a longer name.
- Editor hover and godoc show signatures without prose. That is accepted for an application.
- A contributor who follows Go habit meets the rule on a first PR. CONTRIBUTING.md, section "Comments", explains it in 1 screen.
- Existing comments are removed step by step. A cleanup change deletes comments or renames identifiers and changes nothing else; a reason that a comment held gets its test before the comment goes.
- A CI check rejects every comment outside Rule 2. It arrives in its own PR. Until every file is cleaned, a baseline file lists how many comments each file may still hold, and those numbers only go down.
- When this was decided, about 170 of the 6,098 comment groups qualified to stay.

## References

- `CONTRIBUTING.md`, sections "Clean as you touch" and "Comments".
- Robert C. Martin, Clean Code, chapter 4 "Comments".
- [ADR-0005](./0005-reliable-fast-e2e-tests.md): Reliable Fast E2E Tests.
