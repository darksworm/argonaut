package services

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

// Characterization tests for slice P8 (self-update service). They pin what
// pkg/services/update.go does today, before it is split into small functions.
// No test here downloads anything or replaces the running test binary: HTTP
// goes through p8Transport, and the file steps run under t.TempDir().

const (
	p8LatestURL = "https://api.github.com/repos/darksworm/argonaut/releases/latest"
	p8SumsURL   = "https://dl.example/v2.0.0/checksums.txt"
	p8ZipURL    = "https://dl.example/v2.0.0/argonaut-2.0.0.zip"
	p8TgzURL    = "https://dl.example/v2.0.0/argonaut-2.0.0.tar.gz"
	p8HashLower = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	p8HashMixed = "0123456789ABCDEF0123456789abcdef0123456789ABCDEF0123456789abcdef"
)

var p8RandomSuffix = regexp.MustCompile(`(argonaut-(?:update|permission-test)-)[0-9]+`)

// p8Logs sends the default charm logger to a buffer at debug level, without
// timestamps, for the rest of the test.
func p8Logs(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := cblog.Default()
	buf := &bytes.Buffer{}
	cblog.SetDefault(cblog.NewWithOptions(buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return buf
}

func p8Asset() string {
	return fmt.Sprintf("argonaut-2.0.0-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)
}

func p8AssetURL() string { return "https://dl.example/v2.0.0/" + p8Asset() }

// p8Clean replaces host-specific text (platform, test binary path, random
// temp names, and the old,new pairs given) with placeholders.
func p8Clean(s string, pairs ...string) string {
	base := []string{p8AssetURL(), "<asset-url>", p8Asset(), "<asset>",
		"os=" + runtime.GOOS, "os=<os>", "arch=" + runtime.GOARCH, "arch=<arch>"}
	if exe, err := os.Executable(); err == nil {
		base = append(base, exe, "<exe>")
	}
	detected := "Detected manual installation"
	if p8ExpectedMethod() == model.InstallMethodDocker {
		detected = "Detected Docker environment"
	}
	base = append(base, detected, "Detected <method>", "install_method="+string(p8ExpectedMethod()), "install_method=<detected>")
	s = strings.NewReplacer(append(pairs, base...)...).Replace(s)
	return p8RandomSuffix.ReplaceAllString(s, "${1}<rand>")
}

// p8ExpectedMethod is what DetectInstallMethod returns for the test binary:
// its path holds no Homebrew or /usr/bin/ part, so only the Docker probe counts.
func p8ExpectedMethod() model.InstallMethod {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return model.InstallMethodDocker
	}
	return model.InstallMethodManual
}

func p8Golden(t *testing.T, name, got string) {
	t.Helper()
	file := filepath.Join("testdata", "snapshots", "char_p8_"+name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if string(want) != got {
		t.Errorf("golden %s differs\n--- got:\n%s\n--- want:\n%s", file, got, want)
	}
}

func p8Err(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

type p8Route struct {
	status  int
	body    string
	readErr error
	err     error
}

// p8Transport serves canned answers by exact URL, records each request and
// counts how often a response body is closed.
type p8Transport struct {
	routes map[string]p8Route
	reqs   []string
	closes int
}

func (rt *p8Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.reqs = append(rt.reqs, fmt.Sprintf("%s %s ua=%q", req.Method, req.URL, req.Header.Get("User-Agent")))
	route, ok := rt.routes[req.URL.String()]
	if !ok {
		return nil, errors.New("p8: no route")
	}
	if route.err != nil {
		return nil, route.err
	}
	body := &p8Body{r: strings.NewReader(route.body), err: route.readErr, closes: &rt.closes}
	return &http.Response{StatusCode: route.status, Body: body, Header: http.Header{}, Request: req}, nil
}

func (rt *p8Transport) record() string {
	return fmt.Sprintf("requests: %q\ncloses: %d\n", rt.reqs, rt.closes)
}

type p8Body struct {
	r      io.Reader
	err    error
	closes *int
}

func (b *p8Body) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	return b.r.Read(p)
}

func (b *p8Body) Close() error {
	*b.closes++
	return nil
}

func p8Service(rt *p8Transport) *UpdateServiceImpl {
	return &UpdateServiceImpl{
		httpClient:       &http.Client{Transport: rt},
		githubRepo:       "darksworm/argonaut",
		checkIntervalMin: 45,
	}
}

func p8ReleaseJSON(tag string, assetURLs ...string) string {
	var assets []string
	for _, u := range assetURLs {
		assets = append(assets, fmt.Sprintf(`{"name":%q,"browser_download_url":%q,"size":1}`, path.Base(u), u))
	}
	return fmt.Sprintf(`{"name":%q,"tag_name":%q,"published_at":"2026-03-04T05:06:07Z","assets":[%s]}`,
		"Release "+tag, tag, strings.Join(assets, ","))
}

func p8Release(assetURLs ...string) *GitHubRelease {
	r := &GitHubRelease{}
	for _, u := range assetURLs {
		r.Assets = append(r.Assets, struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		}{Name: path.Base(u), BrowserDownloadURL: u})
	}
	return r
}

type p8Entry struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	linkname string
}

func p8Tar(t *testing.T, entries []p8Entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body)), Typeflag: e.typeflag, Linkname: e.linkname}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header: %v", err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatalf("write tar body: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	return buf.Bytes()
}

func p8Gzip(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(raw); err != nil {
		t.Fatalf("gzip: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

// p8Tree lists every path under root with its owner permission bits and,
// for files, the content. Group and other bits depend on the umask.
func p8Tree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		b.WriteString(p8TreeLine(rel, p, info))
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return b.String()
}

func p8TreeLine(rel, p string, info os.FileInfo) string {
	perm := info.Mode().Perm() & 0o700
	if info.IsDir() {
		return fmt.Sprintf("  %s/ %v\n", rel, perm)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return fmt.Sprintf("  %s %v <%v>\n", rel, perm, err)
	}
	return fmt.Sprintf("  %s %v %q\n", rel, perm, data)
}

func p8WriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}

// p8Unlock gives the owner full access again under root, so t.TempDir can
// delete what a test made read-only.
func p8Unlock(root string) {
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
}

type p8CheckCase struct {
	name    string
	repo    string
	current string
	routes  map[string]p8Route
}

func p8CheckCases() []p8CheckCase {
	full := p8ReleaseJSON("v2.0.0", p8AssetURL(), p8SumsURL)
	sums := "# sums\n" + p8HashMixed + "  " + p8Asset() + "\n"
	ok := func(body string) p8Route { return p8Route{status: http.StatusOK, body: body} }
	return []p8CheckCase{
		{"newer release with checksum", "", "v1.0.0", map[string]p8Route{p8LatestURL: ok(full), p8SumsURL: ok(sums)}},
		{"dev build", "", "dev", map[string]p8Route{p8LatestURL: ok(full), p8SumsURL: ok(sums)}},
		{"newer release, no checksum asset", "", "v1.0.0", map[string]p8Route{p8LatestURL: ok(p8ReleaseJSON("v2.0.0", p8AssetURL()))}},
		{"newer release, checksum status 404", "", "v1.0.0", map[string]p8Route{p8LatestURL: ok(full), p8SumsURL: {status: 404}}},
		{"newer release, no asset for this platform", "", "1.0.0", map[string]p8Route{
			p8LatestURL: ok(p8ReleaseJSON("v2.0.0", "https://dl.example/v2.0.0/argonaut-2.0.0-plan9-mips.tar.gz", p8SumsURL))}},
		{"same version", "", "v2.0.0", map[string]p8Route{p8LatestURL: ok(full)}},
		{"older release", "", "v3.0.0", map[string]p8Route{p8LatestURL: ok(full)}},
		{"bad repo name", "bad\x7frepo", "v1.0.0", nil},
		{"transport error", "", "v1.0.0", map[string]p8Route{p8LatestURL: {err: errors.New("dial refused")}}},
		{"status 403", "", "v1.0.0", map[string]p8Route{p8LatestURL: {status: 403, body: "rate limited"}}},
		{"status 204 with a release body", "", "v1.0.0", map[string]p8Route{p8LatestURL: {status: 204, body: full}, p8SumsURL: ok(sums)}},
		{"body read error", "", "v1.0.0", map[string]p8Route{p8LatestURL: {status: 200, readErr: errors.New("connection reset")}}},
		{"bad JSON", "", "v1.0.0", map[string]p8Route{p8LatestURL: ok("not-json")}},
	}
}

func TestChar_P8_CheckForUpdates(t *testing.T) {
	var out strings.Builder
	for _, tc := range p8CheckCases() {
		out.WriteString(p8RunCheck(t, tc))
	}
	p8Golden(t, "check_for_updates", out.String())
}

func p8RunCheck(t *testing.T, tc p8CheckCase) string {
	logs := p8Logs(t)
	rt := &p8Transport{routes: tc.routes}
	svc := p8Service(rt)
	if tc.repo != "" {
		svc.githubRepo = tc.repo
	}
	before := time.Now()
	info, err := svc.CheckForUpdates(tc.current)
	if info != nil && (info.LastChecked.Before(before) || info.LastChecked.After(time.Now())) {
		t.Errorf("%s: LastChecked %v is not the time of the call", tc.name, info.LastChecked)
	}
	return fmt.Sprintf("== %s (current %q)\ninfo: %s\nerr: %s\n%slogs:\n%s\n",
		tc.name, tc.current, p8InfoText(info), p8Err(err), rt.record(), p8Clean(logs.String()))
}

func p8InfoText(info *model.UpdateInfo) string {
	if info == nil {
		return "<nil>"
	}
	method := string(info.InstallMethod)
	if info.InstallMethod == p8ExpectedMethod() {
		method = "<detected>"
	}
	return p8Clean(fmt.Sprintf("available=%v current=%q latest=%q published=%s method=%s download=%q checksumURL=%q sha=%q interval=%d shown=%v",
		info.Available, info.CurrentVersion, info.LatestVersion, info.PublishedAt.UTC().Format(time.RFC3339), method,
		info.DownloadURL, info.ChecksumURL, info.ChecksumSHA256, info.CheckIntervalMin, info.NotificationShownAt))
}

func TestChar_P8_DetectInstallMethod(t *testing.T) {
	logs := p8Logs(t)
	got := (&UpdateServiceImpl{}).DetectInstallMethod()
	if got != p8ExpectedMethod() {
		t.Fatalf("DetectInstallMethod = %q, want %q", got, p8ExpectedMethod())
	}
	want := "DEBU Detecting install method component=update exec_path=<exe>\nDEBU Detected manual installation component=update\n"
	if got == model.InstallMethodDocker {
		want = "DEBU Detecting install method component=update exec_path=<exe>\nDEBU Detected Docker environment component=update\n"
	}
	exe, _ := os.Executable()
	if got := strings.ReplaceAll(logs.String(), exe, "<exe>"); got != want {
		t.Errorf("logs:\n%s\nwant:\n%s", got, want)
	}
}

// TestChar_P8_DetectInstallMethodChild runs only inside a copy of the test
// binary started by TestChar_P8_DetectInstallMethodPaths.
func TestChar_P8_DetectInstallMethodChild(t *testing.T) {
	if os.Getenv("P8_DETECT_CHILD") != "1" {
		t.Skip("child of TestChar_P8_DetectInstallMethodPaths")
	}
	logs := p8Logs(t)
	method := (&UpdateServiceImpl{}).DetectInstallMethod()
	fmt.Printf("P8METHOD=%s\n%s", method, logs.String())
}

// TestChar_P8_DetectInstallMethodPaths copies the test binary to paths under
// t.TempDir() that look like Homebrew or /usr/bin installs and asks each copy
// which install method it detects. Docker wins over every path. With
// P8_CHILD_COVERDIR set, each copy writes its cover profile there.
func TestChar_P8_DetectInstallMethodPaths(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	for dir, want := range p8PathCases() {
		if got := p8RunCopy(t, data, dir); got != want {
			t.Errorf("binary under %s: got %q, want %q", dir, got, want)
		}
	}
}

// p8PathCases maps a folder to the method and the "Detected ..." log line
// that a binary in it reports.
func p8PathCases() map[string]string {
	brew, manual := "brew: Detected Homebrew installation", "manual: Detected manual installation"
	if p8ExpectedMethod() == model.InstallMethodDocker {
		brew, manual = "docker: Detected Docker environment", "docker: Detected Docker environment"
	}
	return map[string]string{
		"plain/bin":                           manual,
		"opt/homebrew/bin":                    brew,
		"usr/local/Cellar/argonaut/2.0.0/bin": brew,
		"home/linuxbrew/.linuxbrew/bin":       brew,
		"opt/homebrew/usr/bin":                brew,
		"usr/bin":                             p8ExpectedUsrBin(manual),
		"usr/local/bin":                       manual,
	}
}

// p8ExpectedUsrBin derives the /usr/bin/ answer from the same pacman probes
// the code uses, so the test holds on Arch, other Linux and macOS.
func p8ExpectedUsrBin(fallback string) string {
	if p8ExpectedMethod() == model.InstallMethodDocker || runtime.GOOS != "linux" {
		return fallback
	}
	if _, err := os.Stat("/var/lib/pacman/local"); err != nil {
		return fallback
	}
	if matches, err := filepath.Glob("/var/lib/pacman/local/argonaut-*"); err == nil && len(matches) > 0 {
		return "aur: Detected AUR/pacman installation"
	}
	return fallback
}

func p8RunCopy(t *testing.T, data []byte, dir string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), dir, "argonaut-char-test")
	if err := os.MkdirAll(filepath.Dir(bin), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, data, 0o700); err != nil {
		t.Fatal(err)
	}
	args := []string{"-test.run=^TestChar_P8_DetectInstallMethodChild$", "-test.count=1"}
	if coverDir := os.Getenv("P8_CHILD_COVERDIR"); coverDir != "" {
		args = append(args, "-test.coverprofile="+filepath.Join(coverDir, "child_"+strings.ReplaceAll(dir, "/", "_")+".out"))
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "P8_DETECT_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child under %s: %v\n%s", dir, err, out)
	}
	m := regexp.MustCompile(`P8METHOD=(\S*)\n(?:.*\n)*DEBU (Detected [^\n]*) component=update\n`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("child under %s printed no method and log:\n%s", dir, out)
	}
	return string(m[1]) + ": " + string(m[2])
}

// Every case either fails before the download or carries a checksum that does
// not match, so DownloadAndReplace never reaches os.Executable(). The URLs are
// archives (.zip, or .tar.gz with a body that is not gzip): even if the
// checksum step were skipped, nothing could be written over the test binary.
type p8DownloadCase struct {
	name  string
	info  *model.UpdateInfo
	route p8Route
}

func p8DownloadCases() []p8DownloadCase {
	info := func(url, sum string) *model.UpdateInfo {
		return &model.UpdateInfo{CurrentVersion: "v1.0.0", LatestVersion: "v2.0.0", DownloadURL: url, ChecksumSHA256: sum}
	}
	ok := p8Route{status: http.StatusOK, body: "payload"}
	return []p8DownloadCase{
		{"nil info", nil, ok},
		{"no download URL", info("", p8HashLower), ok},
		{"no checksum", info(p8ZipURL, ""), ok},
		{"transport error", info(p8ZipURL, p8HashLower), p8Route{err: errors.New("dial refused")}},
		{"status 404", info(p8ZipURL, p8HashLower), p8Route{status: 404, body: "missing"}},
		{"status 204", info(p8ZipURL, p8HashLower), p8Route{status: 204, body: "payload"}},
		{"body read error", info(p8ZipURL, p8HashLower), p8Route{status: 200, readErr: errors.New("connection reset")}},
		{"checksum mismatch, zip", info(p8ZipURL, p8HashLower), ok},
		{"checksum mismatch, tar.gz", info(p8TgzURL, " "+p8HashMixed+"\n"), ok},
	}
}

func TestChar_P8_DownloadAndReplace(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	var out strings.Builder
	for _, tc := range p8DownloadCases() {
		logs := p8Logs(t)
		var url string
		if tc.info != nil {
			url = tc.info.DownloadURL
		}
		rt := &p8Transport{routes: map[string]p8Route{url: tc.route}}
		err := p8Service(rt).DownloadAndReplace(tc.info)
		fmt.Fprintf(&out, "== %s\nerr: %s\n%slogs:\n%s\n", tc.name, p8Err(err), rt.record(), p8Clean(logs.String()))
	}
	fmt.Fprintf(&out, "TMPDIR after all cases:\n%s", p8Tree(t, tmp))
	p8Golden(t, "download_and_replace", out.String())
}

func TestChar_P8_IsVersionNewer(t *testing.T) {
	cases := []struct {
		newV, current string
		want          bool
	}{
		{"v1.0.0", "dev", true}, {"garbage", "vdev", true}, {"v1.0.0", "DEV", false},
		{"1.0.0", "v1.0.0", false}, {"v1.2.0", "1.1.9", true}, {"v1.10.0", "v1.9.0", true},
		{"v1.9.0", "v1.10.0", false}, {"v1.0", "v1.0.0", false}, {"v1.0.0.1", "v1.0.0", true},
		{"v1.0.0", "v1.0.0.1", false}, {"v2", "v1.9.9", true},
		{"v1.0.0-rc2", "v1.0.0-rc1", true}, {"v1.0.0-rc1", "v1.0.0-rc2", false},
		{"v1.x.1", "v1.x.0", true}, {"v1.x.0", "v1.x.1", false}, {"v1.a", "v1.10", true},
		{"v1.0.0-rc1", "v1.0.0", true}, {"v1.0.0", "v1.0.0-rc1", false}, {"", "", false},
		{"v01.0", "v1.0", false}, {"v1.0.1", "v01.0.0", true}, {"v1.0", "v1.0.", true},
	}
	for _, tc := range cases {
		if got := IsVersionNewer(tc.newV, tc.current); got != tc.want {
			t.Errorf("IsVersionNewer(%q, %q) = %v, want %v", tc.newV, tc.current, got, tc.want)
		}
	}
}

var p8Aliases = map[string]string{"amd64": "x86_64", "arm64": "aarch64", "386": "i386"}

// p8AllAliases lists, per architecture, the names the code accepts in its
// alias search, in the code's order.
var p8AllAliases = map[string][]string{
	"amd64": {"amd64", "x86_64", "x64"},
	"arm64": {"arm64", "aarch64", "arm_64"},
	"386":   {"386", "i386", "x86"},
}

func p8FindCases(alias string) map[string][]string {
	goos, goarch := runtime.GOOS, runtime.GOARCH
	u := func(name string) string { return "https://dl.example/" + name }
	return map[string][]string{
		"1 exact match after others": {u("argonaut-plan9-" + goarch + ".tar.gz"), u("argonaut-" + goos + "-mips.tar.gz"),
			u("argonaut-" + goos + "-" + goarch + ".tar.gz"), u("argonaut-" + goos + "-" + goarch + ".zip")},
		"2 upper-case name":      {u(strings.ToUpper("argonaut-" + goos + "-" + goarch + ".tar.gz"))},
		"3 exact beats an alias": {u("argonaut-" + goos + "-" + alias + ".tar.gz"), u("argonaut-" + goos + "-" + goarch + ".tar.gz")},
		"4 alias only":           {u("argonaut-plan9-" + alias + ".tar.gz"), u("ARGONAUT-" + strings.ToUpper(goos+"-"+alias) + ".tar.gz")},
		"5 no match":             {u("argonaut-plan9-mips.tar.gz"), u("checksums.txt")},
		"6 no assets":            nil,
	}
}

func TestChar_P8_FindDownloadURL(t *testing.T) {
	alias, ok := p8Aliases[runtime.GOARCH]
	if !ok {
		t.Skipf("no alias fixture for GOARCH %s", runtime.GOARCH)
	}
	cases := p8FindCases(alias)
	var out strings.Builder
	for _, name := range []string{"1 exact match after others", "2 upper-case name", "3 exact beats an alias", "4 alias only", "5 no match", "6 no assets"} {
		logs := p8Logs(t)
		got := (&UpdateServiceImpl{}).findDownloadURL(p8Release(cases[name]...))
		fmt.Fprintf(&out, "== %s\nurl: %q\nlogs:\n%s\n", name, got, logs.String())
	}
	upper := strings.ToUpper
	clean := strings.NewReplacer(runtime.GOOS, "<os>", runtime.GOARCH, "<arch>", alias, "<alias>",
		upper(runtime.GOOS), "<OS>", upper(alias), "<ALIAS>", upper(runtime.GOARCH), "<ARCH>")
	p8Golden(t, "find_download_url", clean.Replace(out.String()))
}

// p8NamedRelease builds a release from name, url pairs.
func p8NamedRelease(pairs ...string) *GitHubRelease {
	r := p8Release()
	for i := 0; i+1 < len(pairs); i += 2 {
		r.Assets = append(r.Assets, p8Release("x").Assets[0])
		r.Assets[len(r.Assets)-1].Name, r.Assets[len(r.Assets)-1].BrowserDownloadURL = pairs[i], pairs[i+1]
	}
	return r
}

// A matching asset with an empty URL still ends the search: the result is
// empty and neither the alias search nor the no-match warning runs.
func TestChar_P8_FindDownloadURLEmptyMatch(t *testing.T) {
	alias, ok := p8Aliases[runtime.GOARCH]
	if !ok {
		t.Skipf("no alias fixture for GOARCH %s", runtime.GOARCH)
	}
	exact, aliased := "argonaut-"+runtime.GOOS+"-"+runtime.GOARCH, "argonaut-"+runtime.GOOS+"-"+alias
	releases := []*GitHubRelease{
		p8NamedRelease(exact, "", aliased, "https://dl.example/alias"),
		p8NamedRelease(aliased, "", aliased+"-2", "https://dl.example/alias2"),
	}
	var out strings.Builder
	for i, release := range releases {
		logs := p8Logs(t)
		got := (&UpdateServiceImpl{}).findDownloadURL(release)
		fmt.Fprintf(&out, "== release %d\nurl: %q\nlogs:\n%s\n", i+1, got, logs.String())
	}
	clean := strings.NewReplacer(runtime.GOOS, "<os>", runtime.GOARCH, "<arch>", alias, "<alias>")
	p8Golden(t, "find_download_url_empty_match", clean.Replace(out.String()))
}

// TestChar_P8_FindDownloadURLEveryAlias checks each alias of the host
// architecture on its own, behind an asset for another OS, and that a name
// holding 2 aliases reports the first one in the code's order.
func TestChar_P8_FindDownloadURLEveryAlias(t *testing.T) {
	aliases, ok := p8AllAliases[runtime.GOARCH]
	if !ok {
		t.Skipf("no alias fixture for GOARCH %s", runtime.GOARCH)
	}
	for _, alias := range aliases[1:] {
		name := "argonaut-" + runtime.GOOS + "-" + alias + ".tar.gz"
		p8CheckAlias(t, p8NamedRelease("argonaut-plan9-"+alias, "https://dl.example/plan9", name, "https://dl.example/"+name), alias)
	}
	both := "argonaut-" + runtime.GOOS + "-" + aliases[2] + "-" + aliases[1]
	p8CheckAlias(t, p8NamedRelease(both, "https://dl.example/both"), aliases[1])
}

func p8CheckAlias(t *testing.T, release *GitHubRelease, alias string) {
	t.Helper()
	logs := p8Logs(t)
	want := release.Assets[len(release.Assets)-1]
	if got := (&UpdateServiceImpl{}).findDownloadURL(release); got != want.BrowserDownloadURL {
		t.Errorf("alias %s: url %q, want %q", alias, got, want.BrowserDownloadURL)
	}
	line := fmt.Sprintf("DEBU Found matching asset with alias component=update name=%s alias=%s\n", want.Name, alias)
	if !strings.HasSuffix(logs.String(), line) {
		t.Errorf("alias %s: logs\n%s\nwant last line %q", alias, logs.String(), line)
	}
}

type p8ArchiveCase struct {
	name    string
	url     string
	archive func(t *testing.T) []byte
	setup   func(t *testing.T, root string)
}

func p8BinaryArchive(t *testing.T) []byte {
	return p8Gzip(t, p8Tar(t, []p8Entry{
		{name: "argonaut-2.0.0/", mode: 0o700, typeflag: tar.TypeDir},
		{name: "argonaut-2.0.0/README.md", body: "readme", mode: 0o600, typeflag: tar.TypeReg},
		{name: "argonaut-2.0.0/argonaut", body: "new binary", mode: 0o700, typeflag: tar.TypeReg},
	}))
}

func p8ArchiveOf(entries ...p8Entry) func(t *testing.T) []byte {
	return func(t *testing.T) []byte { return p8Gzip(t, p8Tar(t, entries)) }
}

func p8OldBinary(t *testing.T, root string) {
	p8WriteFile(t, filepath.Join(root, "bin", "argonaut"), "old binary")
}

func p8ArchiveCases() []p8ArchiveCase {
	notGzip := func(t *testing.T) []byte { return []byte("this is not a gzip stream") }
	plain := p8Entry{name: "argonaut", body: "plain binary", mode: 0o600, typeflag: tar.TypeReg}
	dotted := p8Entry{name: "argonaut.txt", body: "notes", mode: 0o600, typeflag: tar.TypeReg}
	noTmp := func(t *testing.T, root string) {
		p8OldBinary(t, root)
		t.Setenv("TMPDIR", filepath.Join(root, "missing"))
	}
	return []p8ArchiveCase{
		{"binary in a folder", p8TgzURL, p8BinaryArchive, p8OldBinary},
		{"binary at the top, no exec bit", p8TgzURL + "?x=1", p8ArchiveOf(plain), p8OldBinary},
		{"zip archive", p8ZipURL, p8BinaryArchive, p8OldBinary},
		{"not gzip", p8TgzURL, notGzip, p8OldBinary},
		{"no binary in archive", p8TgzURL, p8ArchiveOf(dotted), p8OldBinary},
		{"current binary missing", p8TgzURL, p8BinaryArchive, func(*testing.T, string) {}},
		{"temp dir cannot be made", p8TgzURL, p8BinaryArchive, noTmp},
	}
}

func TestChar_P8_DownloadAndExtractArchive(t *testing.T) {
	var out strings.Builder
	for _, tc := range p8ArchiveCases() {
		out.WriteString(p8RunArchive(t, tc))
	}
	p8Golden(t, "download_and_extract_archive", out.String())
}

func p8RunArchive(t *testing.T, tc p8ArchiveCase) string {
	root := t.TempDir()
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	if err := os.Mkdir(filepath.Join(root, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	tc.setup(t, root)
	logs := p8Logs(t)
	err := (&UpdateServiceImpl{}).downloadAndExtractArchive(bytes.NewReader(tc.archive(t)), filepath.Join(root, "bin", "argonaut"), tc.url)
	return p8Clean(fmt.Sprintf("== %s (%s)\nerr: %s\ntree:\n%slogs:\n%s\n", tc.name, tc.url, p8Err(err), p8Tree(t, root), logs.String()), root, "<root>")
}

type p8ExtractCase struct {
	name    string
	archive func(t *testing.T) []byte
}

func p8Reg(name, body string) p8Entry {
	return p8Entry{name: name, body: body, mode: 0o600, typeflag: tar.TypeReg}
}

func p8Dir(name string) p8Entry { return p8Entry{name: name, mode: 0o700, typeflag: tar.TypeDir} }

// p8TruncatedBody is a gzip stream holding a tar header that promises 64
// bytes and only 10 of them.
func p8TruncatedBody(t *testing.T) []byte {
	raw := p8Tar(t, []p8Entry{p8Reg("cut.bin", strings.Repeat("x", 64))})
	return p8Gzip(t, raw[:512+10])
}

func p8ExtractCases() []p8ExtractCase {
	exe := p8Entry{name: "pkg/bin/argonaut", body: "bin", mode: 0o500, typeflag: tar.TypeReg}
	return []p8ExtractCase{
		{"files and folders", p8ArchiveOf(p8Dir("pkg/"), p8Reg("pkg/README.md", "readme"), exe, p8Reg("top.txt", "top"),
			p8Entry{name: "locked/", mode: 0o500, typeflag: tar.TypeDir})},
		{"same file twice is truncated", p8ArchiveOf(p8Reg("f", "long content"), p8Reg("f", "x"))},
		{"empty archive", p8ArchiveOf()},
		{"not gzip", func(t *testing.T) []byte { return []byte("this is not a gzip stream") }},
		{"not tar", func(t *testing.T) []byte { return p8Gzip(t, []byte("short")) }},
		{"truncated body", p8TruncatedBody},
		{"entry escapes", p8ArchiveOf(p8Reg("ok.txt", "ok"), p8Reg("../evil.txt", "owned"))},
		{"entry escapes deep", p8ArchiveOf(p8Reg("a/../../evil.txt", "owned"))},
		{"absolute entry", p8ArchiveOf(p8Reg("/abs.txt", "owned"))},
		{"dot entry", p8ArchiveOf(p8Dir("./"))},
		{"file under a file", p8ArchiveOf(p8Reg("a", "file"), p8Reg("a/b", "child"))},
		{"file over a folder", p8ArchiveOf(p8Dir("d/"), p8Reg("d", "file"))},
		{"folder over a file", p8ArchiveOf(p8Reg("x", "file"), p8Dir("x/"))},
		{"symlink", p8ArchiveOf(p8Reg("ok.txt", "ok"), p8Entry{name: "link", typeflag: tar.TypeSymlink, linkname: "ok.txt"})},
		{"hard link", p8ArchiveOf(p8Reg("ok.txt", "ok"), p8Entry{name: "hard", typeflag: tar.TypeLink, linkname: "ok.txt"})},
		{"unknown type", p8ArchiveOf(p8Entry{name: "fifo", body: "payload", mode: 0o600, typeflag: 'V'})},
	}
}

func TestChar_P8_ExtractTarGz(t *testing.T) {
	var out strings.Builder
	for _, tc := range p8ExtractCases() {
		root := t.TempDir()
		dest := filepath.Join(root, "outer", "dest")
		if err := os.MkdirAll(dest, 0o700); err != nil {
			t.Fatal(err)
		}
		err := (&UpdateServiceImpl{}).extractTarGz(bytes.NewReader(tc.archive(t)), dest)
		out.WriteString(p8Clean(fmt.Sprintf("== %s\nerr: %s\ntree:\n%s\n", tc.name, p8Err(err), p8Tree(t, root)), root, "<root>"))
	}
	p8Golden(t, "extract_tar_gz", out.String())
}

type p8ChecksumCase struct {
	name     string
	release  *GitHubRelease
	download string
	route    p8Route
}

func p8ChecksumCases() []p8ChecksumCase {
	sums := "# comment\n\n" + p8HashLower[:63] + "  " + p8Asset() + "\n" + p8HashMixed + " *" + p8Asset() + "\n"
	rel := p8Release(p8AssetURL(), p8SumsURL)
	ok := p8Route{status: http.StatusOK, body: sums}
	shaName := p8Release("https://dl.example/v2.0.0/argonaut_2.0.0_SHA256SUMS", "https://dl.example/v2.0.0/checksums.txt")
	return []p8ChecksumCase{
		{"found", rel, p8AssetURL(), ok},
		{"first sha256 asset wins", shaName, p8AssetURL(), ok},
		{"asset not listed", rel, "https://dl.example/v2.0.0/other.tar.gz", ok},
		{"no checksum asset", p8Release(p8AssetURL()), p8AssetURL(), ok},
		{"bad download URL", rel, "%zz", ok},
		{"download URL with no name", rel, "https://dl.example/", ok},
		{"download URL with no path", rel, "https://dl.example", ok},
		{"bad checksum URL", p8Release("https://dl.example/sha256\x7f"), p8AssetURL(), ok},
		{"transport error", rel, p8AssetURL(), p8Route{err: errors.New("dial refused")}},
		{"status 500", rel, p8AssetURL(), p8Route{status: 500, body: sums}},
		{"status 204 with a sums body", rel, p8AssetURL(), p8Route{status: 204, body: sums}},
		{"body read error", rel, p8AssetURL(), p8Route{status: 200, readErr: errors.New("connection reset")}},
	}
}

func TestChar_P8_FetchAssetChecksum(t *testing.T) {
	var out strings.Builder
	for _, tc := range p8ChecksumCases() {
		rt := &p8Transport{routes: map[string]p8Route{}}
		for _, a := range tc.release.Assets {
			rt.routes[a.BrowserDownloadURL] = tc.route
		}
		url, sum, err := p8Service(rt).fetchAssetChecksum(tc.release, tc.download)
		fmt.Fprintf(&out, "== %s\nurl: %q\nsum: %q\nerr: %s\n%s\n", tc.name, url, sum, p8Err(err), rt.record())
	}
	p8Golden(t, "fetch_asset_checksum", p8Clean(out.String()))
}

// p8ReplaceCase prepares files under root and returns the new binary path and
// the path of the binary to replace.
type p8ReplaceCase struct {
	name  string
	setup func(t *testing.T, root string) (string, string)
}

func p8Standard(t *testing.T, root string) (string, string) {
	p8WriteFile(t, filepath.Join(root, "new", "argonaut"), "new binary")
	p8WriteFile(t, filepath.Join(root, "bin", "argonaut"), "old binary")
	return filepath.Join(root, "new", "argonaut"), filepath.Join(root, "bin", "argonaut")
}

func p8ReplaceCases() []p8ReplaceCase {
	return []p8ReplaceCase{
		{"success", p8Standard},
		{"current binary missing", func(t *testing.T, root string) (string, string) {
			newBin, execPath := p8Standard(t, root)
			p8Must(t, os.Remove(execPath))
			return newBin, execPath
		}},
		{"current binary read-only", func(t *testing.T, root string) (string, string) {
			newBin, execPath := p8Standard(t, root)
			p8Must(t, os.Chmod(execPath, 0o500))
			return newBin, execPath
		}},
		{"backup path is a folder", func(t *testing.T, root string) (string, string) {
			newBin, execPath := p8Standard(t, root)
			p8Must(t, os.Mkdir(execPath+".backup", 0o700))
			return newBin, execPath
		}},
		{"new binary missing", func(t *testing.T, root string) (string, string) {
			newBin, execPath := p8Standard(t, root)
			p8Must(t, os.Remove(newBin))
			return newBin, execPath
		}},
		{"new binary in a read-only folder (copy fallback)", func(t *testing.T, root string) (string, string) {
			newBin, execPath := p8Standard(t, root)
			p8Must(t, os.Chmod(filepath.Dir(newBin), 0o500))
			return newBin, execPath
		}},
	}
}

// p8PermissionCases need a user that file modes stop; root ignores them.
func p8PermissionCases() []p8ReplaceCase {
	return []p8ReplaceCase{
		{"folder not writable", func(t *testing.T, root string) (string, string) {
			newBin, execPath := p8Standard(t, root)
			p8Must(t, os.Chmod(filepath.Dir(execPath), 0o500))
			return newBin, execPath
		}},
		{"backup exists read-only", func(t *testing.T, root string) (string, string) {
			newBin, execPath := p8Standard(t, root)
			p8WriteFile(t, execPath+".backup", "stale backup")
			p8Must(t, os.Chmod(execPath+".backup", 0o400))
			return newBin, execPath
		}},
	}
}

func p8Must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestChar_P8_ReplaceBinary(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the file modes these cases rely on")
	}
	var out strings.Builder
	for _, tc := range append(p8ReplaceCases(), p8PermissionCases()...) {
		out.WriteString(p8RunReplace(t, tc))
	}
	p8Golden(t, "replace_binary", out.String())
}

func p8RunReplace(t *testing.T, tc p8ReplaceCase) string {
	root := t.TempDir()
	t.Cleanup(func() { p8Unlock(root) })
	newBin, execPath := tc.setup(t, root)
	logs := p8Logs(t)
	err := (&UpdateServiceImpl{}).replaceBinary(newBin, execPath)
	text := fmt.Sprintf("== %s\nerr: %s\ntree:\n%slogs:\n%s\n", tc.name, p8Err(err), p8Tree(t, root), logs.String())
	return p8Clean(text, root, "<root>")
}

func TestChar_P8_ParseChecksumForAsset(t *testing.T) {
	const asset = "argonaut-2.0.0-linux-amd64.tar.gz"
	cases := []struct{ name, contents, want string }{
		{"plain", p8HashLower + "  " + asset, p8HashLower},
		{"binary marker and upper case", p8HashMixed + " *" + asset, p8HashLower},
		{"comments and blanks first", "\n# " + p8HashLower + "  " + asset + "\n   \n" + p8HashMixed + "  " + asset, p8HashLower},
		{"other asset only", p8HashLower + "  other.tar.gz", ""},
		{"short hash", p8HashLower[:63] + "  " + asset, ""},
		{"non-hex hash", strings.Repeat("g", 64) + "  " + asset, ""},
		{"one field", p8HashLower, ""},
		{"first match wins", p8HashLower + "  " + asset + "\n" + strings.Repeat("f", 64) + "  " + asset, p8HashLower},
		{"extra fields", p8HashLower + "  " + asset + "  trailing", p8HashLower},
		{"openssl", "SHA256(" + asset + ")= " + p8HashMixed, p8HashLower},
		{"openssl spaces", "SHA256( " + asset + " )=   " + p8HashLower + "  ", p8HashLower},
		{"openssl other asset", "SHA256(other)= " + p8HashLower, ""},
		{"openssl empty name", "SHA256()= " + p8HashLower, ""},
		{"openssl no equals", "SHA256(" + asset + ") " + p8HashLower, ""},
		{"openssl bad hash", "SHA256(" + asset + ")= xyz", ""},
		{"openssl after miss", "SHA256(other)= " + p8HashLower + "\nSHA256(" + asset + ")= " + strings.Repeat("A", 64), strings.Repeat("a", 64)},
	}
	for _, tc := range cases {
		if got := parseChecksumForAsset(tc.contents, asset); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
