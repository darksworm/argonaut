//go:build e2e && unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
)

var binPath = "a9s_e2e"

var versionedBinPath string

const releasedTestVersion = "2.18.0"

const prebuiltAppEnv = "ARGONAUT_E2E_PREBUILT_APP"

func TestMain(m *testing.M) {
	letHangUpsReachTheAppsUnderNohup()
	if prebuiltApp := os.Getenv(prebuiltAppEnv); prebuiltApp != "" {
		binPath = prebuiltApp
		os.Exit(m.Run())
	}

	buildTestApps()
	code := m.Run()

	_ = os.Remove(binPath)
	_ = os.Remove(versionedBinPath)
	os.Exit(code)
}

func letHangUpsReachTheAppsUnderNohup() {
	if signal.Ignored(syscall.SIGHUP) {
		signal.Notify(make(chan os.Signal, 1), syscall.SIGHUP)
	}
}

func buildTestApps() {
	e2eDir, err := os.Getwd()
	if err != nil {
		fmt.Printf("failed to get working directory: %v\n", err)
		os.Exit(1)
	}
	binPath = e2eDir + "/a9s_e2e"

	fmt.Println("Building a9s test binary…")
	cmd := exec.Command("go", "build", "-o", binPath, "./cmd/app")
	cmd.Dir = ".."
	if err := cmd.Run(); err != nil {
		fmt.Printf("failed to build test binary: %v\n", err)
		os.Exit(1)
	}

	versionedBinPath = e2eDir + "/a9s_e2e_v" + releasedTestVersion
	cmd = exec.Command("go", "build",
		"-ldflags", "-X main.appVersion="+releasedTestVersion,
		"-o", versionedBinPath, "./cmd/app")
	cmd.Dir = ".."
	if err := cmd.Run(); err != nil {
		fmt.Printf("failed to build versioned test binary: %v\n", err)
		os.Exit(1)
	}
}
