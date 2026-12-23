package services

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

const (
	l3ChildVariable = "L3_CHILD_STARTS_FILE"
	l3StillRunning  = "L3 child is still running"
	l3NewBinary     = "new binary"
	l3NewBinaryURL  = "https://dl.example/v2.0.0/argonaut"
	l3NewBinarySum  = "2f17c9ffb972a6c5da72c2b3df01f7e2ccf52dad2c0059dac631232a15126d2e"
)

func l3RunCopiedTestBinary(t *testing.T, dir, childTest string) (binary, output, starts string) {
	t.Helper()
	exe, err := os.Executable()
	p8Must(t, err)
	data, err := os.ReadFile(exe)
	p8Must(t, err)
	root := t.TempDir()
	binary = filepath.Join(root, dir, "argonaut-l3-copy")
	p8Must(t, os.MkdirAll(filepath.Dir(binary), 0o700))
	p8Must(t, os.WriteFile(binary, data, 0o700))
	startsFile := filepath.Join(root, "starts")

	cmd := exec.Command(binary, "-test.run=^"+childTest+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), l3ChildVariable+"="+startsFile)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	started, err := os.ReadFile(startsFile)
	p8Must(t, err)
	return binary, string(out), string(started)
}

func l3RequireCopiedTestBinary(t *testing.T) {
	t.Helper()
	startsFile := os.Getenv(l3ChildVariable)
	if startsFile == "" {
		t.Skip("runs only inside a copy of the test binary")
	}
	exe, err := os.Executable()
	if err != nil || !strings.HasPrefix(exe, filepath.Dir(startsFile)+string(os.PathSeparator)) {
		t.Fatalf("%q is not a copy below %q: %v", exe, filepath.Dir(startsFile), err)
	}
	earlier, err := os.ReadFile(startsFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	p8Must(t, os.WriteFile(startsFile, append(earlier, "started\n"...), 0o600))
	if len(earlier) > 0 {
		os.Exit(3)
	}
}

func TestL3_UpdateCheckIntervalCountsMinutesAndDefaultsToOneHour(t *testing.T) {
	oneHour := int(time.Hour / time.Minute)
	for given, want := range map[int]int{-1: oneHour, 0: oneHour, 1: 1, 45: 45} {
		svc := NewUpdateService(UpdateServiceConfig{CheckIntervalMin: given}).(*UpdateServiceImpl)
		if svc.checkIntervalMin != want {
			t.Errorf("CheckIntervalMin %d gives %d minutes, want %d", given, svc.checkIntervalMin, want)
		}
	}
}

func TestL3_RestartApplicationChild(t *testing.T) {
	l3RequireCopiedTestBinary(t)
	if err := (&UpdateServiceImpl{}).RestartApplication(); err != nil {
		t.Fatal(err)
	}
	fmt.Println(l3StillRunning)
}

func TestL3_RestartApplicationLeavesTheRestartToTheUserSoTheTerminalStaysIntact(t *testing.T) {
	_, output, starts := l3RunCopiedTestBinary(t, "bin", "TestL3_RestartApplicationChild")
	if starts != "started\n" {
		t.Errorf("the application started %d times, want once", strings.Count(starts, "started"))
	}
	if !strings.Contains(output, l3StillRunning) || !strings.Contains(output, "Please restart argonaut manually.") {
		t.Errorf("want a running process that asks for a manual restart, got:\n%s", output)
	}
}

func TestL3_PackageManagerUpdateCheckChild(t *testing.T) {
	l3RequireCopiedTestBinary(t)
	rt := &p8Transport{routes: map[string]p8Route{
		p8LatestURL: {status: http.StatusOK, body: p8ReleaseJSON("v2.0.0", p8AssetURL())},
	}}
	info, err := p8Service(rt).CheckForUpdates("v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("manual=%v url=%s\n", info.InstallMethod == model.InstallMethodManual, info.DownloadURL)
}

func TestL3_PackageManagerInstallsGetADownloadURLToo(t *testing.T) {
	_, output, _ := l3RunCopiedTestBinary(t, "opt/homebrew/bin", "TestL3_PackageManagerUpdateCheckChild")
	if want := "manual=false url=" + p8AssetURL() + "\n"; !strings.Contains(output, want) {
		t.Errorf("want %q in:\n%s", want, output)
	}
}

func TestL3_DirectBinaryUpdateChild(t *testing.T) {
	l3RequireCopiedTestBinary(t)
	rt := &p8Transport{routes: map[string]p8Route{l3NewBinaryURL: {status: http.StatusOK, body: l3NewBinary}}}
	err := p8Service(rt).DownloadAndReplace(&model.UpdateInfo{DownloadURL: l3NewBinaryURL, ChecksumSHA256: l3NewBinarySum})
	if err != nil {
		t.Fatal(err)
	}
}

func TestL3_DownloadThatIsNoArchiveIsInstalledAsTheExecutableItself(t *testing.T) {
	binary, _, _ := l3RunCopiedTestBinary(t, "bin", "TestL3_DirectBinaryUpdateChild")
	want := "  " + filepath.Base(binary) + " -rwx------ \"" + l3NewBinary + "\"\n"
	if got := p8Tree(t, filepath.Dir(binary)); got != want {
		t.Errorf("folder of the executable holds\n%s\nwant only\n%s", got, want)
	}
}

func TestL3_MoveFileRenamesSoTheRunningBinaryIsNeverWrittenInto(t *testing.T) {
	root := t.TempDir()
	newBin, execPath := p8Standard(t, root)
	running := filepath.Join(root, "running")
	p8Must(t, os.Link(execPath, running))
	before, err := os.Stat(newBin)
	p8Must(t, err)

	p8Must(t, (&UpdateServiceImpl{}).moveFile(newBin, execPath))

	after, err := os.Stat(execPath)
	p8Must(t, err)
	if !os.SameFile(before, after) {
		t.Error("the new binary was copied, want it renamed")
	}
	if got, err := os.ReadFile(running); err != nil || string(got) != "old binary" {
		t.Errorf("the running binary now reads %q (%v)", got, err)
	}
}

func TestL3_CopyFileKeepsTheExecutableBit(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "argonaut"), filepath.Join(root, "argonaut.backup")
	p8WriteFile(t, src, "old binary")

	p8Must(t, (&UpdateServiceImpl{}).copyFile(src, dst))

	if got, want := p8Tree(t, root), "  argonaut -rwx------ \"old binary\"\n  argonaut.backup -rwx------ \"old binary\"\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

type l3FindCase struct {
	name  string
	files map[string]os.FileMode
	want  string
}

func (tc l3FindCase) check(t *testing.T) {
	root := t.TempDir()
	for name, mode := range tc.files {
		p8WriteFile(t, filepath.Join(root, name), "x")
		p8Must(t, os.Chmod(filepath.Join(root, name), mode))
	}
	got, err := (&UpdateServiceImpl{}).findBinaryInDir(root, "argonaut")
	if tc.want == "" {
		if got != "" || err == nil {
			t.Errorf("got (%q, %v), want an error", got, err)
		}
		return
	}
	if err != nil || got != filepath.Join(root, tc.want) {
		t.Errorf("got (%q, %v), want %s", got, err, tc.want)
	}
}

func TestL3_FindBinaryInDir(t *testing.T) {
	for _, tc := range []l3FindCase{
		{"no extension, no exec bit", map[string]os.FileMode{"argonaut": 0o600}, "argonaut"},
		{"extension with exec bit", map[string]os.FileMode{"argonaut.bin": 0o700}, "argonaut.bin"},
		{"extension without exec bit", map[string]os.FileMode{"argonaut.txt": 0o600}, ""},
		{"longer name", map[string]os.FileMode{"my-argonaut-2": 0o700}, "my-argonaut-2"},
		{"only the folder has the name", map[string]os.FileMode{"argonaut-2.0.0/README": 0o700}, ""},
		{"nested", map[string]os.FileMode{"a/b/argonaut": 0o700}, "a/b/argonaut"},
		{"first of a folder", map[string]os.FileMode{"d/argonaut": 0o700, "d/argonaut-extra": 0o700}, "d/argonaut"},
	} {
		t.Run(tc.name, tc.check)
	}
}

func TestL3_ExactPlatformNameWinsOverAnEarlierAlias(t *testing.T) {
	alias, ok := p8Aliases[runtime.GOARCH]
	if !ok {
		alias = "unused"
	}
	release := p8Release(
		fmt.Sprintf("https://dl.example/argonaut-%s-%s.tar.gz", runtime.GOOS, alias),
		p8AssetURL(),
	)
	if got := (&UpdateServiceImpl{}).findDownloadURL(release); got != p8AssetURL() {
		t.Errorf("got %q, want the exact name %q", got, p8AssetURL())
	}
}
