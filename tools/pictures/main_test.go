package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	forgetTheRepoOfAGitHook()
	os.Exit(m.Run())
}

func forgetTheRepoOfAGitHook() {
	for _, variable := range os.Environ() {
		if name, _, _ := strings.Cut(variable, "="); strings.HasPrefix(name, "GIT_") {
			os.Unsetenv(name)
		}
	}
}

func TestAnUnknownStepIsRefused(t *testing.T) {
	for _, args := range [][]string{nil, {"recrod"}, {"record"}} {
		if err := run(t.TempDir(), args, io.Discard); err == nil {
			t.Errorf("%q: want an error", args)
		}
	}
}

func TestTheReportAlsoGoesToTheSummaryOfTheGitHubRun(t *testing.T) {
	root := repoWithCommittedRecording(t, recordedFiles{"help", "apps.png", "help.txt"})
	recordAgain(t, root, recordedFiles{"help", "apps.png", "help-with-a-new-key.txt"})
	writeIn(t, root+"/summary.md", "Earlier step\n")
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(root, "summary.md"))

	if err := run(root, []string{"keep-real-changes"}, io.Discard); err != nil {
		t.Fatal(err)
	}

	summary, _ := os.ReadFile(filepath.Join(root, "summary.md"))
	if !strings.HasPrefix(string(summary), "Earlier step\n") || !strings.Contains(string(summary), "• w watch") {
		t.Errorf("summary: %s", summary)
	}
}
