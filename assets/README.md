# Screenshots & GIFs

[vhs](https://github.com/charmbracelet/vhs) records every picture in this
folder against a local demo cluster. The tapes are in `tapes/`. They all use
`tapes/demo-config.toml` (tokyo-night, no update check, no snow on the logo),
so the pictures match.

The 2 logos (`argonaut_logo_light.svg`, `argonaut_logo_dark.svg`) are drawn by
hand. No command makes them.

## Make the pictures again

```sh
make pictures
```

This is the only command you need. The `pictures` workflow runs the same one. It:

1. starts the demo cluster with fixed versions of Argo CD and Argo Rollouts
2. brings the demo apps into the state that the tapes expect
   (`scripts/prep-pictures.sh`)
3. builds the app
4. records each tape. When vhs says `recording failed`, it tries the tape up
   to 3 times. `demo.tape` gets only 1 try, because it changes the cluster: it
   resumes the canary and rolls back `history-demo`.
5. compresses the pictures
6. puts each picture back that did not really change

It takes about 15 minutes. It uses the `argocd-demo` cluster on your machine:
the `history-demo` app and the canary Rollout there start from scratch.

You need Docker, Go, `make`, `git`, `less` and the tools below. On Linux
(x86_64), a script installs those tools in a folder of your choice, with fixed
versions and checksums from `tapes/versions.env`. The script itself needs
`curl`, `unzip` and Python 3.12 to 3.14 with `pip`. It puts the 2 fonts in
`~/.local/share/fonts/argonaut-pictures`:

```sh
./scripts/install-picture-tools.sh ~/.cache/picture-tools
PATH=~/.cache/picture-tools/bin:$PATH make pictures
```

| Tool | What it does |
|------|--------------|
| `vhs` 2 | records the tapes. It needs no `ttyd` and no browser |
| `ffmpeg` | makes the GIFs |
| `delta` | formats the diff in `diff.tape` and `demo.tape` |
| `k3d`, `kubectl`, `argocd` | run the demo cluster |
| Python with Pillow | reduces the colors of the screenshots |
| JetBrains Mono, DejaVu Sans | the font, and the symbols it does not have |

With other versions or fonts, all pictures look a little different, so all of
them count as changed.

## The workflow

`.github/workflows/pictures.yml` starts in 2 ways:

- **By itself:** when a push to main changes a golden file (`*.golden`),
  because then the look of the app has probably changed.
- **By hand:** on GitHub, open "Actions", choose `pictures`, click "Run
  workflow" and keep the branch `main`. `gh workflow run pictures.yml` does the
  same. It records all pictures, also when no golden file changed. On another
  branch, the run skips both jobs: it records nothing and proposes nothing.

What a run does:

- **No picture really changed:** the run ends green and opens no pull request.
- **A picture changed:** the run opens a pull request to main, from the branch
  `bot/readme-pictures`. A later run updates that pull request.
- **A run failed:** open it on GitHub and choose "Re-run jobs".

The pull request goes to main and not into the release pull request.
release-please builds the release branch again from main, with a force push,
each time the release notes change. Pictures on that branch would be lost.

The commit type is `docs:`. It is not in the changelog and starts no release.

### When a picture counts as changed

Times, ages, commits and pod names differ in each recording. So the workflow
does not compare the files byte by byte. A picture counts as changed when 1 of
these differs from the picture on main:

- **its size**
- **its words:** the texts on the screen, without ages, dates, commits, random
  pod names and event counts. They are in `tapes/words/`
- **its main colors:** a color on at least 0.1% of the picture that has no close
  match in the other picture

`demo`, `events` and `resource_actions` show live data of the cluster. There, up
to 20% of the lines may differ. The summary of the run says how many did.

The rule misses:

- something that only moved, with the same words and colors
- a color that changed only a little (up to 16 of 255 per channel), or on less
  than 0.1% of the picture
- 2 parts that swapped their colors
- a small change of words that shows only in `demo`, `events` or
  `resource_actions`

To record such a change anyway, run `make pictures` and delete the old words
file first, for example `git rm assets/tapes/words/apps.txt` in a commit of its
own.

### Check the pull request

1. Click "Approve workflows to run". GitHub does not start the checks by itself
   on a pull request that a workflow opened.
2. Compare each picture in "Files changed". Is each change one that you expect
   from the last changes of the app?
3. Read the changed words in `tapes/words/`.
4. Look for an error text, a "Loading" screen, an empty list or a cut-off dialog.
5. Watch each changed GIF to the end.
6. Check that the pull request holds only pictures and words files.

If main changed back after the pull request was opened, and a later run found no
difference, close the pull request by hand.

## The tapes

| Tape | Picture |
|------|---------|
| `apps.tape` | `argonaut_apps.png`: live apps list |
| `sync.tape` | `argonaut_sync.png`: sync confirmation |
| `diff.tape` | `argonaut_diff.png`: diff with delta |
| `rollback.tape` | `argonaut_rollback.png`: deployment history |
| `delete_apps.tape` | `argonaut_delete_apps.png`: delete confirmation for several apps |
| `syncpolicy_apps.tape` | `argonaut_syncpolicy_apps.png`: sync policy of several apps. The README does not show it |
| `resource_actions.tape` | `argonaut_resource_actions.png`: actions on a Rollout |
| `help.tape` | `argonaut_help.png`: the `:help` screen |
| `demo.tape` | `argonaut_demo.gif`: tour of all features |
| `events_pane.tape` | `argonaut_events.gif`: tree and events pane |
| `themes.tape` | `argonaut_themes.gif`: theme picker |

`make pictures` takes all tapes in the folder. A tape that uses the
`history-demo` app also needs its name in `TAPES_WITH_HISTORY` in the
`Makefile`. Give a new tape an `Output <name>_screens.txt` line, with the
`<name>` of its picture `argonaut_<name>`. The tests in `tools/pictures`
check this.

- **Order:** `rollback.tape` and `demo.tape` need the `history-demo` app, so they
  come last. In the other tapes, that app would move the rows. `demo.tape` is
  the very last one, because it resumes the canary and rolls back an app.
- **Size:** `FontSize 20` and `Width 1440` give about 114 columns, easy to read
  at a glance. The events pane beside the tree needs at least 100 columns.
  `demo.tape` is `1920x900`: it shows both views with 2 panes, and the help
  screen, which is cut off below about 780 px of height.
- `Hide` and `Show` cut out the start of the app and the typing of commands, so
  that a recording starts on the interesting screen.
- Run vhs from the repo root. The tapes use relative paths, because the vhs
  parser refuses some absolute ones.

To record only 1 tape on a cluster that is ready, run this from the repo root.
The first command removes old raw pictures, because `quantize.py` would rewrite
their pictures too:

```sh
rm -f ./*_raw.png
go build -o ./argonaut-demo ./cmd/app
go run ./tools/pictures record help
python3 assets/tapes/quantize.py
```

## Compression

**Screenshots:** a terminal has few colors, so `tapes/quantize.py` saves PNGs
with 256 indexed colors. That makes them about 4 times smaller with no visible
loss. It uses the octree method. Median cut with few colors washes out the
theme colors.

**GIFs:** `tools/pictures` encodes them again with ffmpeg and **1 palette for the
whole GIF**.

- 1080 px of width is enough: GitHub shows the README column at about 830 px.
- `argonaut_events.gif` shows 1 theme and gets 96 colors. The others get 256.
- Never use a palette per frame (`palettegen=stats_mode=single` with
  `paletteuse=new=1`). Each frame then becomes a full picture, and the themes GIF
  grows from 0.5 MB to 6 MB.
