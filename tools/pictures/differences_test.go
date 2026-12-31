package main

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRecordingTheSameAppAgainMakesNoDifference(t *testing.T) {
	before, after := recordingIn(t, "events.gif", "events.txt"), recordingIn(t, "events-recorded-again.gif", "events-recorded-again.txt")
	if got := differences(before, after, nothingMayDiffer); len(got) > 0 {
		t.Errorf("only ages, pod names and the order of events differ, got %q", got)
	}
}

func TestANewKeyInTheHelpIsADifference(t *testing.T) {
	before, after := recordingIn(t, "apps.png", "help.txt"), recordingIn(t, "apps.png", "help-with-a-new-key.txt")
	want := []string{
		"gone: K open in k9s • Ctrl+S sync policy • Ctrl+D delete • c confirm prune",
		"new: K open in k9s • Ctrl+S sync policy • Ctrl+D delete • c confirm prune • w watch",
	}
	if got := differences(before, after, nothingMayDiffer); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAnotherGreenIsADifferenceAlthoughTheWordsAreTheSame(t *testing.T) {
	before, after := recordingIn(t, "apps.png", "help.txt"), recordingIn(t, "apps-other-green.png", "help.txt")
	if got := differences(before, after, nothingMayDiffer); !slices.Contains(got, "gone: colour #9ccb68") {
		t.Errorf("got %q", got)
	}
}

func TestAnotherSizeIsADifference(t *testing.T) {
	before := recording{picture: picture{size: image.Pt(1440, 720)}}
	after := recording{picture: picture{size: image.Pt(1440, 780)}}
	if got, want := differences(before, after, nothingMayDiffer), []string{"size: 1440x780, was 1440x720"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLiveDataMayDifferInSomeLinesButNotInMost(t *testing.T) {
	before := recording{words: []string{"a", "b", "c", "d", "e", "f", "g", "h", "Rollout Healthy"}}
	aLittle := recording{words: []string{"a", "b", "c", "d", "e", "f", "g", "h", "Rollout Progressing"}}
	aLot := recording{words: []string{"a", "b", "c", "d", "e", "F", "G", "H", "Rollout Healthy"}}
	if got := differences(before, aLittle, liveDataMayDiffer); len(got) > 0 {
		t.Errorf("2 of 10 lines differ, got %q", got)
	}
	if got := differences(before, aLot, liveDataMayDiffer); len(got) != 6 {
		t.Errorf("6 of 12 lines differ, got %q", got)
	}
}

func recordingIn(t *testing.T, pictureName, screensName string) recording {
	t.Helper()
	screens, err := os.ReadFile(filepath.Join("testdata", screensName))
	if err != nil {
		t.Fatal(err)
	}
	return recording{picture: pictureIn(t, pictureName), words: wordsOn(string(screens))}
}
