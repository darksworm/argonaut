package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "base")
	return dir
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = isolatedGitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func isolatedGitEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
}

func runBaseBaseline(t *testing.T, repo, rev string) (string, string, error) {
	t.Helper()
	script, err := filepath.Abs("base-baseline.sh")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "base-baseline.tsv")
	cmd := exec.Command(script, rev, out)
	cmd.Dir = repo
	cmd.Env = isolatedGitEnv()
	log, err := cmd.CombinedOutput()
	return out, string(log), err
}

func TestBaseBaselineCopiesThePresentFile(t *testing.T) {
	want := baselineHeader + "pkg/a.go\t1\n"
	out, log, err := runBaseBaseline(t, gitRepo(t, map[string]string{".comment-baseline.tsv": want}), "HEAD")
	if err != nil {
		t.Fatalf("exit: %v\n%s", err, log)
	}
	if got := readFile(t, out); got != want {
		t.Errorf("copied baseline:\n%s\nwant:\n%s", got, want)
	}
}

func TestBaseBaselineSkipsAnAbsentFile(t *testing.T) {
	out, log, err := runBaseBaseline(t, gitRepo(t, map[string]string{"main.go": "package main\n"}), "HEAD")
	if err != nil {
		t.Fatalf("exit: %v\n%s", err, log)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("an absent base baseline wrote %s (stat: %v)", out, err)
	}
	if !strings.Contains(log, "no .comment-baseline.tsv") {
		t.Errorf("output does not say the base has no baseline:\n%s", log)
	}
}

func TestBaseBaselineFailsOnAGitError(t *testing.T) {
	out, log, err := runBaseBaseline(t, gitRepo(t, map[string]string{".comment-baseline.tsv": "pkg/a.go\t1\n"}), "no-such-rev")
	if err == nil {
		t.Fatalf("exit 0 for an unreadable revision, want an error\n%s", log)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a failed read wrote %s (stat: %v)", out, err)
	}
}

func TestBaseBaselineFailsOnAnUnreadableBlob(t *testing.T) {
	repo := gitRepo(t, map[string]string{".comment-baseline.tsv": "pkg/a.go\t1\n"})
	blob := git(t, repo, "rev-parse", "HEAD:.comment-baseline.tsv")
	if err := os.Remove(filepath.Join(repo, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if _, log, err := runBaseBaseline(t, repo, "HEAD"); err == nil {
		t.Fatalf("exit 0 for an unreadable baseline blob, want an error\n%s", log)
	}
}

func TestBaseBaselineReadsFromASubdirectory(t *testing.T) {
	want := "pkg/a.go\t1\n"
	repo := gitRepo(t, map[string]string{".comment-baseline.tsv": want})
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	out, log, err := runBaseBaseline(t, sub, "HEAD")
	if err != nil {
		t.Fatalf("exit: %v\n%s", err, log)
	}
	if got := readFile(t, out); got != want {
		t.Errorf("copied baseline:\n%s\nwant:\n%s", got, want)
	}
}

func TestBaseBaselineTestsLeaveTheCallersRepoAlone(t *testing.T) {
	caller := gitRepo(t, map[string]string{"main.go": "package main\n"})
	head := git(t, caller, "rev-parse", "HEAD")
	t.Setenv("GIT_DIR", filepath.Join(caller, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(caller, ".git", "index"))
	repo := gitRepo(t, map[string]string{".comment-baseline.tsv": "pkg/a.go\t1\n"})
	if _, log, err := runBaseBaseline(t, repo, "HEAD"); err != nil {
		t.Fatalf("exit: %v\n%s", err, log)
	}
	if got := git(t, caller, "rev-parse", "HEAD"); got != head {
		t.Errorf("the caller's HEAD moved from %s to %s", head, got)
	}
	if files := git(t, caller, "ls-files"); files != "main.go" {
		t.Errorf("the caller's index holds %q, want main.go", files)
	}
}
