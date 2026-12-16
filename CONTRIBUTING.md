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

Keep Go doc comments and comments that explain why. Drop comments that repeat
the code you're changing. Edits to comments, formatting or `go.sum` checksums
alone don't trigger cleanup.

For a large function like `Model.Update`, apply the limits to just the part
you're changing. For example, if you change how search handles pasted text,
extract that branch into a helper and leave the other modes alone.

Before opening a PR, use `git diff -W origin/main -- '*.go'` to see the full
functions you changed. Check the limits by hand during review. CI runs
Staticcheck separately with `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...`.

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
