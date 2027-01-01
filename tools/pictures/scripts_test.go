package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const standInThatLogsItsCall = `#!/bin/sh
printf '%s\n' "${0##*/} $*" >> program-calls
`

func TestThePreparationBringsTheDemoAppsIntoTheStateOfTheTapes(t *testing.T) {
	const kubectl = "kubectl --context k3d-argocd-demo "
	assertCalls(t, callsOfScript(t, "scripts/prep-pictures.sh", "argocd", "kubectl"), []string{
		kubectl + "-n argocd get application history-demo",
		"argocd app delete history-demo --yes",
		kubectl + "-n argocd wait application/history-demo --for=delete --timeout=120s",
		kubectl + "-n argocd wait application/rollout-bluegreen application/rollout-canary application/test-dev application/test-prod application/app-of-apps application/test-staging --for=create --timeout=120s",
		"argocd app set rollout-canary --sync-policy none",
		kubectl + "-n argonaut-demo delete rollout canary-demo --ignore-not-found",
		"argocd app sync rollout-bluegreen",
		"argocd app sync rollout-canary",
		"argocd app sync test-dev",
		"argocd app sync test-prod",
		"argocd app wait rollout-bluegreen rollout-canary test-dev test-prod --health --timeout 300",
		"argocd app set rollout-canary --sync-policy automated",
		"argocd app set test-dev --sync-policy automated",
		"argocd app set test-prod --sync-policy automated",
		"argocd app set rollout-bluegreen --sync-policy none",
		kubectl + `-n argonaut-demo patch rollout canary-demo --type json -p [{"op":"replace","path":"/spec/template/spec/containers/0/image","value":"nginx:1.26"}]`,
		kubectl + "-n argonaut-demo wait rollout/canary-demo --for=jsonpath={.status.phase}=Paused --timeout=180s",
		kubectl + "-n argonaut-demo delete pods -l app=bluegreen-demo",
		"argocd app wait rollout-bluegreen --health --timeout 180",
	})
}

func TestTheSetupOfTheDemoClusterDownloadsTheManifestsOfTheWantedVersions(t *testing.T) {
	for name, setup := range map[string]struct {
		argocdVersion, rolloutsVersion string
		want                           []string
	}{
		"without fixed versions": {"", "", []string{
			"https://raw.githubusercontent.com/argoproj/argo-cd/stable/manifests/install.yaml",
			"https://github.com/argoproj/argo-rollouts/releases/latest/download/install.yaml",
		}},
		"with fixed versions": {"v3.6.7", "v1.11.0", []string{
			"https://raw.githubusercontent.com/argoproj/argo-cd/v3.6.7/manifests/install.yaml",
			"https://github.com/argoproj/argo-rollouts/releases/download/v1.11.0/install.yaml",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ARGOCD_VERSION", setup.argocdVersion)
			t.Setenv("ROLLOUTS_VERSION", setup.rolloutsVersion)
			assertCalls(t, addressesIn(callsOfScript(t, "argocd/setup-fixed.sh", "k3d", "kubectl")), setup.want)
		})
	}
}

func addressesIn(calls []string) []string {
	return regexp.MustCompile(`https://\S+`).FindAllString(strings.Join(calls, "\n"), -1)
}

func callsOfScript(t *testing.T, script string, standIns ...string) []string {
	t.Helper()
	root := t.TempDir()
	for _, program := range standIns {
		writeIn(t, root+"/bin/"+program, standInThatLogsItsCall)
	}
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	path, err := filepath.Abs(filepath.Join(repoRoot, script))
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(path)
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return strings.Split(strings.TrimSpace(callsOf(t, root, "program")), "\n")
}

func assertCalls(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
