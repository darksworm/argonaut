package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const vhsThatFailsTwice = `#!/bin/sh
echo "$1" >> vhs-calls
if [ "$(wc -l < vhs-calls)" -lt 3 ]; then echo "recording failed" >&2; exit 1; fi
`

const vhsThatFindsAMistakeInTheTape = `#!/bin/sh
echo "$1" >> vhs-calls
echo "Invalid command: Tpye" >&2
exit 1
`

const vhsThatAlwaysFails = `#!/bin/sh
echo "$1" >> vhs-calls
echo "recording failed" >&2
exit 1
`

func TestATapeIsTriedAgainWhenTheRecordingFails(t *testing.T) {
	root := rootWithProgram(t, "vhs", vhsThatFailsTwice)
	if err := recordTapes(root, []string{"apps"}); err != nil {
		t.Fatal(err)
	}
	if got, want := callsOf(t, root, "vhs"), strings.Repeat("assets/tapes/apps.tape\n", 3); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestATapeIsNotTriedForEver(t *testing.T) {
	root := rootWithProgram(t, "vhs", vhsThatAlwaysFails)
	if err := recordTapes(root, []string{"apps", "help"}); err == nil || !strings.Contains(err.Error(), "apps") {
		t.Errorf("want an error that names the tape, got %v", err)
	}
	if got := strings.Count(callsOf(t, root, "vhs"), "\n"); got != 3 {
		t.Errorf("vhs ran %d times, want 3", got)
	}
}

func TestAMistakeInATapeIsNotTriedAgain(t *testing.T) {
	root := rootWithProgram(t, "vhs", vhsThatFindsAMistakeInTheTape)
	if err := recordTapes(root, []string{"apps"}); err == nil {
		t.Error("want an error")
	}
	if got := strings.Count(callsOf(t, root, "vhs"), "\n"); got != 1 {
		t.Errorf("vhs ran %d times, want 1", got)
	}
}

const vhsThatDrawsAGif = `#!/bin/sh
echo raw > assets/argonaut_events.gif
`

const ffmpegThatWritesItsLastArgument = `#!/bin/sh
echo "$*" >> ffmpeg-calls
for last; do :; done
echo small > "$last"
`

func TestAGifIsCompressedWithOnePaletteForAllFrames(t *testing.T) {
	root := rootWithProgram(t, "vhs", vhsThatDrawsAGif)
	writeIn(t, root+"/bin/ffmpeg", ffmpegThatWritesItsLastArgument)
	writeIn(t, root+"/assets/tapes/events_pane.tape", "Output assets/argonaut_events.gif\nOutput events_screens.txt\n")

	if err := recordTapes(root, []string{"events_pane"}); err != nil {
		t.Fatal(err)
	}

	if got := callsOf(t, root, "ffmpeg"); !strings.Contains(got, "palettegen=max_colors=96[p]") || strings.Contains(got, "stats_mode=single") {
		t.Errorf("ffmpeg got %s", got)
	}
	if small, _ := os.ReadFile(filepath.Join(root, "assets/argonaut_events.gif")); string(small) != "small\n" {
		t.Errorf("the GIF holds %q", small)
	}
}

func TestAStillNeedsNoFfmpeg(t *testing.T) {
	root := rootWithProgram(t, "vhs", "#!/bin/sh\n")
	writeIn(t, root+"/bin/ffmpeg", ffmpegThatWritesItsLastArgument)
	if err := recordTapes(root, []string{"apps"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "ffmpeg-calls")); err == nil {
		t.Error("ffmpeg ran for a tape without a GIF in assets")
	}
}

func rootWithProgram(t *testing.T, name, script string) string {
	t.Helper()
	root := t.TempDir()
	writeIn(t, root+"/bin/"+name, script)
	writeIn(t, root+"/assets/tapes/apps.tape", "Output screenshot_discard.gif\n")
	writeIn(t, root+"/assets/tapes/help.tape", "Output screenshot_discard.gif\n")
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	pauseBeforeTheNextTry = 0
	return root
}

func callsOf(t *testing.T, root, name string) string {
	t.Helper()
	calls, err := os.ReadFile(filepath.Join(root, name+"-calls"))
	if err != nil {
		t.Fatal(err)
	}
	return string(calls)
}
