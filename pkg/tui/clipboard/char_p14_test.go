package clipboard

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// p14Script records its own name and arguments in calls.log and its stdin in <name>.stdin.
// It uses only shell builtins, because PATH holds only the test dir and /bin/cat is not on every system.
const p14Script = "#!/bin/sh\nprintf '%s|' @N@ \"$@\" >> '@D@/calls.log'\nprintf '\\n' >> '@D@/calls.log'\n" +
	"{ while IFS= read -r l; do printf '%s\\n' \"$l\"; done; printf '%s' \"$l\"; } > '@D@/@N@.stdin'\nexit @X@\n"

// p14Env points PATH at an empty temp dir, so no test can reach a real clipboard tool.
func p14Env(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the auto-detect arm under test is the linux one")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	SetCopyCommand("")
	t.Cleanup(func() { SetCopyCommand("") })
	return dir
}

func p14Fake(t *testing.T, path string, exit int) {
	t.Helper()
	r := strings.NewReplacer("@N@", filepath.Base(path), "@D@", filepath.Dir(path), "@X@", strconv.Itoa(exit))
	if err := os.WriteFile(path, []byte(r.Replace(p14Script)), 0o755); err != nil {
		t.Fatal(err)
	}
}

func p14Read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "<none>"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func p14ExitCode(err error) int {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return -1
	}
	return exitErr.ExitCode()
}

func TestChar_P14_CopyNativeCustomCommand(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/mycopy", 0)
	p14Fake(t, dir+"/xclip", 0)
	SetCopyCommand("  " + dir + "/mycopy   --sel  clip ")
	if err := copyNative("hello\nworld"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "mycopy|--sel|clip|\n" {
		t.Fatalf("calls = %q", got)
	}
	if got := p14Read(t, dir+"/mycopy.stdin"); got != "hello\nworld" {
		t.Fatalf("stdin = %q", got)
	}
}

func TestChar_P14_CopyNativeCustomFromPath(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/mycopy", 0)
	SetCopyCommand("mycopy -x")
	if err := copyNative("t"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "mycopy|-x|\n" {
		t.Fatalf("calls = %q", got)
	}
}

func TestChar_P14_CopyNativeCustomFails(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/mycopy", 3)
	p14Fake(t, dir+"/xclip", 0)
	SetCopyCommand(dir + "/mycopy")
	if err := copyNative("t"); p14ExitCode(err) != 3 {
		t.Fatalf("err = %v, want exit status 3", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "mycopy|\n" {
		t.Fatalf("calls = %q, want no fallback to xclip", got)
	}
}

func TestChar_P14_CopyNativeCustomBlank(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/xclip", 0)
	SetCopyCommand(" \t ")
	if err := copyNative("t"); err != exec.ErrNotFound {
		t.Fatalf("err = %v, want exec.ErrNotFound itself", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "<none>" {
		t.Fatalf("calls = %q", got)
	}
}

func TestChar_P14_CopyNativeCustomMissing(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/xclip", 0)
	SetCopyCommand(dir + "/nope")
	if err := copyNative("t"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("absolute: err = %v", err)
	}
	SetCopyCommand("nope --flag")
	if err := copyNative("t"); !errors.Is(err, exec.ErrNotFound) || err == exec.ErrNotFound {
		t.Fatalf("on PATH: err = %v, want a wrapped exec.ErrNotFound", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "<none>" {
		t.Fatalf("calls = %q", got)
	}
}

func TestChar_P14_CopyNativeAutoXclip(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/xclip", 0)
	p14Fake(t, dir+"/xsel", 0)
	if err := copyNative("héllo\n"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "xclip|-selection|clipboard|\n" {
		t.Fatalf("calls = %q", got)
	}
	if got := p14Read(t, dir+"/xclip.stdin"); got != "héllo\n" {
		t.Fatalf("stdin = %q", got)
	}
}

func TestChar_P14_CopyNativeAutoXsel(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/xsel", 0)
	if err := copyNative("abc"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "xsel|--clipboard|--input|\n" {
		t.Fatalf("calls = %q", got)
	}
	if got := p14Read(t, dir+"/xsel.stdin"); got != "abc" {
		t.Fatalf("stdin = %q", got)
	}
}

func TestChar_P14_CopyNativeAutoNone(t *testing.T) {
	p14Env(t)
	if err := copyNative("abc"); err != exec.ErrNotFound {
		t.Fatalf("err = %v, want exec.ErrNotFound itself", err)
	}
}

func TestChar_P14_CopyNativeAutoXclipFails(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/xclip", 1)
	p14Fake(t, dir+"/xsel", 0)
	if err := copyNative("abc"); p14ExitCode(err) != 1 {
		t.Fatalf("err = %v, want exit status 1", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "xclip|-selection|clipboard|\n" {
		t.Fatalf("calls = %q, want no fallback to xsel", got)
	}
}

func TestChar_P14_CopyNativeAutoXclipNotExecutable(t *testing.T) {
	dir := p14Env(t)
	if err := os.WriteFile(dir+"/xclip", []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p14Fake(t, dir+"/xsel", 2)
	if err := copyNative("abc"); p14ExitCode(err) != 2 {
		t.Fatalf("err = %v, want xsel's exit status 2", err)
	}
	if got := p14Read(t, dir+"/calls.log"); got != "xsel|--clipboard|--input|\n" {
		t.Fatalf("calls = %q", got)
	}
}
