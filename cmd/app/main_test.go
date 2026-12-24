package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/config"
)

var testHome string

var unpinnedModelClock = newModelClock

var midsummerNoon = time.Date(2026, time.June, 24, 12, 0, 0, 0, time.Local)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "argonaut-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "create test home:", err)
		os.Exit(1)
	}
	testHome = dir
	isolateConfigEnv(dir)
	newModelClock = func() time.Time { return midsummerNoon }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func isolateConfigEnv(home string) {
	os.Setenv("HOME", home)
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	os.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	for _, name := range []string{"ARGONAUT_CONFIG", "ARGOCD_CONFIG", "ARGOCD_CONFIG_DIR"} {
		os.Unsetenv(name)
	}
}

func TestMain_NewModelsDoNotReadTheDayTheSuiteRuns(t *testing.T) {
	if now := NewModel(nil).now(); !now.Equal(midsummerNoon) {
		t.Errorf("a new model reads %v, want the pinned %v", now, midsummerNoon)
	}
}

func TestMain_ConfigPathIsInsideTestHome(t *testing.T) {
	if path := config.GetArgonautConfigPath(); !strings.HasPrefix(path, testHome+string(filepath.Separator)) {
		t.Errorf("config path %s is outside the test home %s", path, testHome)
	}
}
