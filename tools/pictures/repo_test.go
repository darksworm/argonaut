package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	repoRoot         = "../.."
	picturesWorkflow = ".github/workflows/pictures.yml"
)

type workflow struct {
	On struct {
		Push struct {
			Branches []string
			Paths    []string
		}
	}
	Permissions map[string]string
	Jobs        map[string]struct {
		If          string
		Needs       string
		Permissions map[string]string
		Steps       []struct{ With map[string]string }
	}
}

func TestEachRecordedPictureOfTheReadmeHasATape(t *testing.T) {
	recorded := picturesOfTheTapes(t)
	for _, link := range regexp.MustCompile(`assets/argonaut_\w+\.(png|gif)`).FindAllString(repoFile(t, "README.md"), -1) {
		if !slices.Contains(recorded, link) {
			t.Errorf("no tape makes %s", link)
		}
	}
}

func TestEachTapeSavesTheScreensOfItsPicture(t *testing.T) {
	for _, tape := range repoGlob(t, "assets/tapes/*.tape") {
		picture := pictureOfTape(repoFile(t, tape))
		name := strings.TrimPrefix(strings.TrimSuffix(picture, filepath.Ext(picture)), "assets/argonaut_")
		if want := "\nOutput " + name + screensSuffix + "\n"; !strings.Contains(repoFile(t, tape), want) {
			t.Errorf("%s: want the line %q", tape, strings.TrimSpace(want))
		}
	}
}

func TestEachPictureWithLiveDataHasATape(t *testing.T) {
	recorded := strings.Join(picturesOfTheTapes(t), " ")
	for _, name := range picturesWithLiveData {
		if !strings.Contains(recorded, "assets/argonaut_"+name+".") {
			t.Errorf("no tape makes %s", name)
		}
	}
}

func TestMakePicturesRecordsEachTapeOnceAndTheDemoThatChangesTheClusterLast(t *testing.T) {
	recorded := tapesRecordedBy(stepsOfMakePictures(t))
	if len(recorded) == 0 || recorded[len(recorded)-1] != tapeThatChangesTheCluster {
		t.Errorf("recorded in this order: %v", recorded)
	}
	slices.Sort(recorded)
	if want := tapeNames(t); !slices.Equal(recorded, want) {
		t.Errorf("recorded %v, want %v", recorded, want)
	}
}

func TestOnlyTheTapesThatShowTheHistoryAppComeAfterIt(t *testing.T) {
	steps := stepsOfMakePictures(t)
	seeded := slices.Index(steps, "./scripts/seed-history.sh")
	if seeded < 0 {
		t.Fatal("make pictures does not seed the history app")
	}
	withHistory := tapesRecordedBy(steps[seeded:])
	for _, name := range tapeNames(t) {
		showsHistory := strings.Contains(repoFile(t, "assets/tapes/"+name+".tape"), `Type "/history-demo"`)
		if slices.Contains(withHistory, name) != showsHistory {
			t.Errorf("%s: shows the history app: %t, recorded after it: %t", name, showsHistory, !showsHistory)
		}
	}
}

func TestMakePicturesEndsWithSmallStillsAndOnlyRealChanges(t *testing.T) {
	steps := stepsOfMakePictures(t)
	want := []string{"python3 assets/tapes/quantize.py", "go run ./tools/pictures keep-real-changes"}
	if got := steps[max(0, len(steps)-2):]; !slices.Equal(got, want) {
		t.Errorf("the last steps are %q, want %q", got, want)
	}
}

func stepsOfMakePictures(t *testing.T) []string {
	t.Helper()
	command := exec.Command("make", "-n", "--no-print-directory", "pictures")
	command.Dir = repoRoot
	steps, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, steps)
	}
	return strings.Split(strings.TrimSpace(string(steps)), "\n")
}

func tapesRecordedBy(steps []string) []string {
	var tapes []string
	for _, step := range steps {
		if names, isRecording := strings.CutPrefix(step, "go run ./tools/pictures record "); isRecording {
			tapes = append(tapes, strings.Fields(names)...)
		}
	}
	return tapes
}

func tapeNames(t *testing.T) []string {
	t.Helper()
	var names []string
	for _, tape := range repoGlob(t, "assets/tapes/*.tape") {
		names = append(names, strings.TrimSuffix(filepath.Base(tape), ".tape"))
	}
	slices.Sort(names)
	return names
}

func TestAnyChangedGoldenFileStartsTheWorkflow(t *testing.T) {
	filters := readWorkflow(t).On.Push.Paths
	goldens := trackedFiles(t, "*.golden")
	if len(goldens) == 0 {
		t.Fatal("git lists no golden files")
	}
	for _, golden := range goldens {
		if !anyFilterMatches(filters, golden) {
			t.Errorf("a change of %s starts no recording", golden)
		}
	}
}

func TestMergingThePicturesDoesNotStartTheWorkflowAgain(t *testing.T) {
	filters := readWorkflow(t).On.Push.Paths
	for _, file := range append(picturesOfTheTapes(t), "assets/tapes/words/apps.txt", "CHANGELOG.md") {
		if anyFilterMatches(filters, file) {
			t.Errorf("a change of %s starts the workflow", file)
		}
	}
}

func TestOnlyAPushToMainOrAStartByHandWithoutInputsStartsTheWorkflow(t *testing.T) {
	var parsed struct{ On map[string]any }
	if err := yaml.Unmarshal([]byte(repoFile(t, picturesWorkflow)), &parsed); err != nil {
		t.Fatal(err)
	}
	if inputs, offered := parsed.On["workflow_dispatch"]; !offered || inputs != nil {
		t.Errorf("start by hand offered: %t, inputs: %v", offered, inputs)
	}
	if len(parsed.On) != 2 || !slices.Equal(readWorkflow(t).On.Push.Branches, []string{"main"}) {
		t.Errorf("the workflow starts on %v", parsed.On)
	}
}

func TestNoStepNeedsDataThatOnlyAPushHas(t *testing.T) {
	if found := regexp.MustCompile(`github\.event\b[.\w]*`).FindAllString(repoFile(t, picturesWorkflow), -1); found != nil {
		t.Errorf("a start by hand has no %v", found)
	}
}

func TestAStartByHandOnAnotherBranchThanMainRunsNoJob(t *testing.T) {
	const mainOfARepositoryThatRecords = "github.ref == 'refs/heads/main' && (github.repository == 'darksworm/argonaut' || vars.RECORD_PICTURES == 'true')"
	if got := readWorkflow(t).Jobs["record"].If; got != mainOfARepositoryThatRecords {
		t.Errorf("record runs if %q, want %q", got, mainOfARepositoryThatRecords)
	}
	if got := readWorkflow(t).Jobs["open-pull-request"].Needs; got != "record" {
		t.Errorf("open-pull-request needs %q, so it can run without a recording", got)
	}
}

func TestOnlyTheJobThatOpensThePullRequestMayWrite(t *testing.T) {
	parsed := readWorkflow(t)
	if len(parsed.Permissions) != 0 {
		t.Errorf("rights for all jobs: %v", parsed.Permissions)
	}
	if got, want := parsed.Jobs["record"].Permissions, map[string]string{"contents": "read"}; !maps.Equal(got, want) {
		t.Errorf("record may %v, want %v", got, want)
	}
	if got, want := parsed.Jobs["open-pull-request"].Permissions, map[string]string{"contents": "write", "pull-requests": "write"}; !maps.Equal(got, want) {
		t.Errorf("open-pull-request may %v, want %v", got, want)
	}
}

func TestEachActionIsPinnedToACommit(t *testing.T) {
	actions := regexp.MustCompile(`uses: (\S+)`).FindAllStringSubmatch(repoFile(t, picturesWorkflow), -1)
	if len(actions) == 0 {
		t.Fatal("found no action")
	}
	for _, action := range actions {
		if !regexp.MustCompile(`@[0-9a-f]{40}$`).MatchString(action[1]) {
			t.Errorf("%s is not pinned", action[1])
		}
	}
}

func TestThePullRequestHoldsPicturesAndTheirWordsAndNothingElse(t *testing.T) {
	filters := pathsInThePullRequest(t)
	for _, picture := range picturesOfTheTapes(t) {
		words := "assets/tapes/words/" + strings.TrimSuffix(strings.TrimPrefix(picture, "assets/argonaut_"), filepath.Ext(picture)) + ".txt"
		if !anyFilterMatches(filters, picture) || !anyFilterMatches(filters, words) {
			t.Errorf("%s or %s would be missing", picture, words)
		}
	}
	for _, file := range []string{"README.md", "assets/README.md", "assets/argonaut_logo_dark.svg", "assets/tapes/demo-config.toml", ".github/workflows/test.yml", "tools/pictures/testdata/apps.png"} {
		if anyFilterMatches(filters, file) {
			t.Errorf("%s could get into the pull request", file)
		}
	}
}

func TestWithoutAChangedPictureNoPullRequestIsOpened(t *testing.T) {
	if got, want := readWorkflow(t).Jobs["open-pull-request"].If, "needs.record.outputs.changed == 'true'"; got != want {
		t.Errorf("open-pull-request runs if %q, want %q", got, want)
	}
}

func pathsInThePullRequest(t *testing.T) []string {
	t.Helper()
	for _, step := range readWorkflow(t).Jobs["open-pull-request"].Steps {
		if paths := step.With["add-paths"]; paths != "" {
			return strings.Fields(paths)
		}
	}
	t.Fatal("no step sets add-paths")
	return nil
}

func trackedFiles(t *testing.T, pattern string) []string {
	t.Helper()
	return strings.Fields(gitIn(t, repoRoot, "ls-files", "--", pattern))
}

func anyFilterMatches(filters []string, file string) bool {
	return slices.ContainsFunc(filters, func(filter string) bool {
		pattern := regexp.QuoteMeta(filter)
		pattern = strings.ReplaceAll(pattern, `\*\*`, ".*")
		pattern = strings.ReplaceAll(pattern, `\*`, "[^/]*")
		return regexp.MustCompile("^" + pattern + "$").MatchString(file)
	})
}

func picturesOfTheTapes(t *testing.T) []string {
	t.Helper()
	var pictures []string
	for _, tape := range repoGlob(t, "assets/tapes/*.tape") {
		pictures = append(pictures, pictureOfTape(repoFile(t, tape)))
	}
	return pictures
}

func pictureOfTape(tape string) string {
	if gif := gifInAssets.FindStringSubmatch(tape); gif != nil {
		return gif[1]
	}
	still := regexp.MustCompile(`(?m)^Screenshot (\w+)_raw\.png$`).FindStringSubmatch(tape)
	if still == nil {
		return ""
	}
	return "assets/argonaut_" + still[1] + ".png"
}

func repoGlob(t *testing.T, pattern string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(repoRoot, pattern))
	if err != nil || len(found) == 0 {
		t.Fatalf("%s: found %d files, error %v", pattern, len(found), err)
	}
	for i, path := range found {
		found[i], _ = filepath.Rel(repoRoot, path)
	}
	return found
}

func repoFile(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(repoRoot, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func readWorkflow(t *testing.T) workflow {
	t.Helper()
	var parsed workflow
	if err := yaml.Unmarshal([]byte(repoFile(t, picturesWorkflow)), &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed
}
