# Contributing

When contributing to this repository, please first discuss the change you wish to make via issue, email, or any other method with the owners of this repository before making a change.

If you haven't let us know what/how/why you're working on, your contribution might get rejected, but please don't get discouraged - just get a 👍 from one of the maintainers in the issues section and you're ready to rock and roll.

If you'd like to contribute, but don't know where to start - check the issues labeled "good first issue".

🤖 AI aided contributions are welcome. Just make sure to add proper test coverage!

## Clean as you touch

When you add a production Go function or change its logic or signature, bring
it within these limits in the same PR. Split it into helpers if needed.

- Keep it to 30 lines from the signature to the closing brace, with at most
  2 levels of nested control flow.
- Use at most 3 parameters, excluding a leading `context.Context`. Prefer named
  options to a series of boolean flags like `prune`, `force` and `dryRun`.

Write no comments in Go code. Say it in a name, a type or a test; see
[Comments](#comments). Deleting comments, edits to formatting, or `go.sum`
checksums alone don't trigger cleanup.

For a large function like `Model.Update`, apply the limits to just the part
you're changing. For example, if you change how search handles pasted text,
extract that branch into a helper and leave the other modes alone.

Before opening a PR, use `git diff -W origin/main -- '*.go'` to see the full
functions you changed. Check the limits by hand during review. CI runs
Staticcheck separately with `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...`.

## Comments

Go code in this repository carries no comments, with the 3 exceptions below.
A comment is a sign that the code does not yet say it. Move the meaning into
the code:

| The comment says | Do this instead |
|---|---|
| what a function, type, variable or field is or does | Give it a name that says so. This includes Go doc comments, also on exported names: argonaut is an app, and nothing imports its packages. |
| what the next lines do | Extract them into a function or a variable with that name. |
| how the code behaves in a special case | Write a test with that name. |
| why the code is the way it is | Write a test that fails when someone changes it, and name the test after the reason. A long reason goes into an ADR under `docs/architecture/decisions/`. |
| that this code must match or change together with other code | Make it one piece of code. If you can't, write a test that fails when the two drift apart. |
| why an e2e test sleeps instead of polling | Give the duration a name that says so: `time.Sleep(longEnoughToShowNoModal)` ([ADR-0006](./docs/architecture/decisions/0006-go-code-carries-no-comments.md)). |
| TODO or FIXME | Open an issue. |

Don't leave commented-out code, section banners or notes about history; git
keeps the history.

What may stay:

1. **Tool directives**: `//go:build`, `//go:embed`, `//go:generate`, and a
   suppression that names its check and gives a reason
   (`//lint:ignore SA1019 the replacement needs Argo CD 2.9`).
2. **A licence notice** of third-party code, above the `package` clause.
3. **A why-comment**, written `// why: ...`, at most 4 lines, and only when
   both are true: no name and no test in this repository can carry the
   reason, and without it a maintainer would likely change the code and break
   it. In practice that is a fact about something outside the repository
   (how an Argo CD version, a terminal, the OS or a dependency behaves) or a
   hazard that no deterministic test catches (a race, a lock order). Name the
   outside thing and its version. A workaround links its upstream issue.

`go run ./tools/commentguard` checks this, and CI runs it. Files that are
not cleaned yet have an allowance in `.comment-baseline.tsv`; that number
only goes down. A new why-comment needs the `why-budget` line in that file
raised by 1 in the same PR.

## Characterization tests

A `TestChar_` test pins what the code does today, so a refactor can prove that
it changed nothing. Many of them compare with a golden file in the package's
`testdata/snapshots` folder (`char_*.golden`). To update goldens there, name
the tests with a pattern: `make char-goldens RUN='^TestChar_V5_'`.
`make goldens` is for the `TestGolden_` tests only.

Every golden change in a PR must be intended. Read the diff line by line, and
say in the PR which lines changed and why. A few of these tests pin a known
bug. Don't change such a golden or expected value to make the test pass: fix
the bug in its own `fix:` commit, and let it change there on purpose.

## How to Contribute a New Theme

To add a new theme to the project:

1. **Add your theme to the presets map** in `pkg/theme/presets.go`:

```go
"your-theme-name": {
    Accent: lipgloss.Color("#your-accent-color"),
    Warning: lipgloss.Color("#your-warning-color"),
    Dim: lipgloss.Color("#your-dim-color"),
    Success: lipgloss.Color("#your-success-color"),
    Danger: lipgloss.Color("#your-danger-color"),
    Progress: lipgloss.Color("#your-progress-color"),
    Unknown: lipgloss.Color("#your-unknown-color"),
    Info: lipgloss.Color("#your-info-color"),
    Text: lipgloss.Color("#your-text-color"),
    Gray: lipgloss.Color("#your-gray-color"),
    SelectedBG: lipgloss.Color("#your-selected-bg"),
    CursorSelectedBG: lipgloss.Color("#your-cursor-selected-bg"),
    CursorBG: lipgloss.Color("#your-cursor-bg"),
    Border: lipgloss.Color("#your-border-color"),
    MutedBG: lipgloss.Color("#your-muted-bg"),
    ShadeBG: lipgloss.Color("#your-shade-bg"),
    DarkBG: lipgloss.Color("#your-dark-bg"),
},
```

2. **Test your theme**:
```bash
go run cmd/app/*.go --theme your-theme-name
```

3. **Submit a pull request** with your theme addition.
