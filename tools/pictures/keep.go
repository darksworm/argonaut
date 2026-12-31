package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const screensSuffix = "_screens.txt"

var picturesWithLiveData = []string{"demo", "events", "resource_actions"}

type committedFiles struct {
	picture string
	words   string
}

func keepOnlyRealChanges(root string, report io.Writer) error {
	recorded, err := filepath.Glob(filepath.Join(root, "*"+screensSuffix))
	if err != nil {
		return err
	}
	for _, screens := range recorded {
		name := strings.TrimSuffix(filepath.Base(screens), screensSuffix)
		if err := keepIfChanged(root, name, report); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func keepIfChanged(root, name string, report io.Writer) error {
	files, err := filesOf(root, name)
	if err != nil {
		return err
	}
	after, err := newRecording(root, name, files)
	if err != nil {
		return err
	}
	before, err := committedRecording(root, files)
	if err != nil {
		return err
	}
	changes := changesSince(before, after, name)
	if len(changes) > 0 {
		reportChanged(report, files.picture, changes)
		return nil
	}
	reportUnchanged(report, files.picture, ignoredLines(before.words, after.words))
	_, err = git(root, "checkout", "HEAD", "--", files.picture, files.words)
	return err
}

func filesOf(root, name string) (committedFiles, error) {
	for _, extension := range []string{".png", ".gif"} {
		picture := "assets/argonaut_" + name + extension
		if _, err := os.Stat(filepath.Join(root, picture)); err == nil {
			return committedFiles{picture: picture, words: "assets/tapes/words/" + name + ".txt"}, nil
		}
	}
	return committedFiles{}, fmt.Errorf("no assets/argonaut_%s.png or .gif", name)
}

func newRecording(root, name string, files committedFiles) (recording, error) {
	screens, err := os.ReadFile(filepath.Join(root, name+screensSuffix))
	if err != nil {
		return recording{}, err
	}
	words := strings.Join(wordsOn(string(screens)), "\n") + "\n"
	if err := writeFile(filepath.Join(root, files.words), words); err != nil {
		return recording{}, err
	}
	content, err := os.ReadFile(filepath.Join(root, files.picture))
	if err != nil {
		return recording{}, err
	}
	return decodeRecording(content, words)
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func decodeRecording(content []byte, words string) (recording, error) {
	decoded, err := decodePicture(content)
	return recording{picture: decoded, words: strings.Split(strings.TrimSpace(words), "\n")}, err
}

func committedRecording(root string, files committedFiles) (*recording, error) {
	committed, err := git(root, "ls-tree", "--name-only", "HEAD", "--", files.picture, files.words)
	if err != nil || strings.Count(string(committed), "\n") < 2 {
		return nil, err
	}
	content, err := git(root, "show", "HEAD:"+files.picture)
	if err != nil {
		return nil, err
	}
	words, err := git(root, "show", "HEAD:"+files.words)
	if err != nil {
		return nil, err
	}
	before, err := decodeRecording(content, string(words))
	return &before, err
}

func git(root string, args ...string) ([]byte, error) {
	command := exec.Command("git", args...)
	command.Dir = root
	command.Stderr = os.Stderr
	return command.Output()
}

func changesSince(before *recording, after recording, name string) []string {
	if before == nil {
		return []string{"new: no earlier recording to compare with"}
	}
	if slices.Contains(picturesWithLiveData, name) {
		return differences(*before, after, liveDataMayDiffer)
	}
	return differences(*before, after, nothingMayDiffer)
}

func reportChanged(report io.Writer, picture string, changes []string) {
	fmt.Fprintf(report, "- `%s`: changed\n", picture)
	for _, change := range changes {
		fmt.Fprintf(report, "  - %s\n", change)
	}
}

func ignoredLines(before, after []string) string {
	different, all := countDifferentLines(before, after)
	if different == 0 {
		return ""
	}
	return fmt.Sprintf(", but %d of %d lines of live data differ", different, all)
}

func reportUnchanged(report io.Writer, picture, ignored string) {
	fmt.Fprintf(report, "- `%s`: unchanged%s\n", picture, ignored)
}
