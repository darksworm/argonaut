# Sync policy editor test coverage

| Mutants killed | Before, saved review `c83c1649` | After, tests `7e097ae` |
| --- | ---: | ---: |
| Gaps 1–11 | 0/23 | 23/23 |
| Command parsing edge cases (M04, M05) | 0/2 | 2/2 |
| Full suite | 44/72 (61.1%) | 69/72 (95.8%) |

The saved `run_mutants.py` reproduced all 28 prior survivors on merged main
(`0d17cd4`). The full run used the same `mutants.json` unchanged. All 72
mutants applied and compiled. The new tests caught every targeted mutation.

| Gaps | Behavior | Newly killed |
| --- | --- | --- |
| 1–2, 5 | Dialog keys, command validation and dispatch, Self heal shortcut | I04, I01, I05, M14 |
| 3–4 | Mixed controls, display and per-app writes | M06, M10, M11, V04, M20, M21 |
| 6 | Same name in two namespaces | M08, M22, S16 |
| 7 | Watch updates before and during a save | M17, W01, W02, W04 |
| 8–10 | Missing server, version lookup and refresh, Argo CD 4.0 | S01, S02, A04, P03 |
| 11 | Narrow list and Self heal pane row | V02, V03 |

The remaining survivors are S07 (redundant target check), L01 (duplicate
lock keys) and L03 (lock ordering across namespaces). The editor prevents
duplicate targets and does not normally issue overlapping saves of that kind.

## Verification

- `go test ./...` passed. The focused tests passed 3 runs with `-race`.
- `go vet ./...` reported unreachable code in `cmd/app/input_handlers.go:785`
  on both main and the test branch. All other vet checks passed.
- `go test -tags e2e ./e2e -count=1 -parallel 4` ran once. Only
  `TestTreeViewFilter` failed, timing out after 3 seconds waiting for the
  match count or Pod highlight.
