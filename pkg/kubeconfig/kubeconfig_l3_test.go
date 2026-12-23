package kubeconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func l3Write(t *testing.T, path, currentContext string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("current-context: "+currentContext+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func l3HomeWithKubeconfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	l3Write(t, filepath.Join(home, ".kube", "config"), "from-home")
	return home
}

func l3LoadedContext(t *testing.T) string {
	t.Helper()
	kc, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return kc.GetCurrentContext()
}

func TestL3_LoadReadsTheHomeKubeconfigWhenKUBECONFIGIsUnset(t *testing.T) {
	l3HomeWithKubeconfig(t)
	t.Setenv("KUBECONFIG", "")
	if got := l3LoadedContext(t); got != "from-home" {
		t.Errorf("current context = %q, want from-home", got)
	}
}

func TestL3_LoadPrefersKUBECONFIGOverTheHomeKubeconfig(t *testing.T) {
	path := filepath.Join(l3HomeWithKubeconfig(t), "other")
	l3Write(t, path, "from-env")
	t.Setenv("KUBECONFIG", path)
	if got := l3LoadedContext(t); got != "from-env" {
		t.Errorf("current context = %q, want from-env", got)
	}
}

func TestL3_InClusterURLMeansTheCurrentContext(t *testing.T) {
	for _, url := range []string{"https://kubernetes.default.svc", "https://kubernetes.default.svc/"} {
		if got, err := (&Kubeconfig{CurrentContext: "here"}).FindContextByServerURL(url); err != nil || got != "here" {
			t.Errorf("%s: got (%q, %v), want the current context", url, got, err)
		}
		if got, err := (&Kubeconfig{}).FindContextByServerURL(url); err == nil || got != "" {
			t.Errorf("%s without a current context: got (%q, %v), want an error", url, got, err)
		}
	}
}

func TestL3_UnknownServerURLGivesAnErrorAndNoContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	l3Write(t, path, "here")
	t.Setenv("KUBECONFIG", path)
	if got, err := FindContextByServerURL("https://unknown.example.com"); err == nil || got != "" {
		t.Errorf("got (%q, %v), want an error and no context", got, err)
	}
}

func TestL3_FindContextByNameMatchesTheWholeName(t *testing.T) {
	kc := &Kubeconfig{}
	kc.Contexts = make([]struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster string `yaml:"cluster"`
		} `yaml:"context"`
	}, 1)
	kc.Contexts[0].Name = "prod"
	for _, name := range []string{"pro", "prod-eu", "PROD", " prod"} {
		if got, found := kc.FindContextByName(name); found || got != "" {
			t.Errorf("%q: got (%q, %v), want no match", name, got, found)
		}
	}
}
