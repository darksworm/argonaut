package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPictureThatOnlyLooksNewIsPutBack(t *testing.T) {
	root := repoWithCommittedRecording(t, recordedFiles{"events", "events.gif", "events.txt"})
	recordAgain(t, root, recordedFiles{"events", "events-recorded-again.gif", "events-recorded-again.txt"})

	report := keepUnchangedIn(t, root)

	if status := gitIn(t, root, "status", "--porcelain"); status != "" {
		t.Errorf("git still sees changes:\n%s", status)
	}
	if !strings.Contains(report, "argonaut_events.gif`: unchanged") {
		t.Errorf("report: %s", report)
	}
}

func TestAPictureWithANewKeyStaysAndTheReportNamesTheKey(t *testing.T) {
	root := repoWithCommittedRecording(t, recordedFiles{"help", "apps.png", "help.txt"})
	recordAgain(t, root, recordedFiles{"help", "apps.png", "help-with-a-new-key.txt"})

	report := keepUnchangedIn(t, root)

	if status := gitIn(t, root, "status", "--porcelain"); status != " M assets/tapes/words/help.txt\n" {
		t.Errorf("status: %s", status)
	}
	if !strings.Contains(report, "argonaut_help.png`: changed") || !strings.Contains(report, "• w watch") {
		t.Errorf("report: %s", report)
	}
}

func TestAPictureInAnotherGreenStays(t *testing.T) {
	root := repoWithCommittedRecording(t, recordedFiles{"apps", "apps.png", "help.txt"})
	recordAgain(t, root, recordedFiles{"apps", "apps-other-green.png", "help.txt"})

	keepUnchangedIn(t, root)

	if status := gitIn(t, root, "status", "--porcelain"); status != " M assets/argonaut_apps.png\n" {
		t.Errorf("status: %s", status)
	}
}

func TestTheReportCountsTheLiveLinesItIgnores(t *testing.T) {
	root := repoWithCommittedRecording(t, recordedFiles{"events", "events.gif", "events.txt"})
	recordAgain(t, root, recordedFiles{"events", "events.gif", "events.txt"})
	writeIn(t, root+"/events_screens.txt", testdata(t, "events.txt")+"BackOff\n")

	report := keepUnchangedIn(t, root)

	if !strings.Contains(report, "argonaut_events.gif`: unchanged, but 1 of 38 lines of live data differ") {
		t.Errorf("report: %s", report)
	}
}

func TestAPictureWithoutAnEarlierRecordingStays(t *testing.T) {
	root := repoWithCommittedRecording(t, recordedFiles{"apps", "apps.png", "help.txt"})
	recordAgain(t, root, recordedFiles{"help", "apps.png", "help.txt"})

	report := keepUnchangedIn(t, root)

	if status := gitIn(t, root, "status", "--porcelain", "-uall"); !strings.Contains(status, "?? assets/argonaut_help.png") {
		t.Errorf("status: %s", status)
	}
	if !strings.Contains(report, "no earlier recording") {
		t.Errorf("report: %s", report)
	}
}

func TestScreensWithoutTheirPictureFail(t *testing.T) {
	root := t.TempDir()
	writeIn(t, root+"/apps_screens.txt", "Ready")
	if err := keepOnlyRealChanges(root, &strings.Builder{}); err == nil {
		t.Error("want an error that names the missing picture")
	}
}

type recordedFiles struct{ name, picture, screens string }

func repoWithCommittedRecording(t *testing.T, files recordedFiles) string {
	t.Helper()
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	writeIn(t, root+"/.gitignore", "/*_screens.txt\n")
	commitAllIn(t, root)
	recordAgain(t, root, files)
	if err := keepOnlyRealChanges(root, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	commitAllIn(t, root)
	return root
}

func commitAllIn(t *testing.T, root string) {
	t.Helper()
	gitIn(t, root, "add", ".")
	gitIn(t, root, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "docs: pictures")
}

func recordAgain(t *testing.T, root string, files recordedFiles) {
	t.Helper()
	writeIn(t, root+"/assets/argonaut_"+files.name+filepath.Ext(files.picture), testdata(t, files.picture))
	writeIn(t, root+"/"+files.name+"_screens.txt", testdata(t, files.screens))
}

func keepUnchangedIn(t *testing.T, root string) string {
	t.Helper()
	var report strings.Builder
	if err := keepOnlyRealChanges(root, &report); err != nil {
		t.Fatal(err)
	}
	return report.String()
}

func testdata(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func writeIn(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func gitIn(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return string(output)
}
