package main

import (
	"flag"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
)

func m1KeepHelpColors(t *testing.T) {
	t.Helper()
	vars := []*color.Color{&helpTitleColor, &helpSectionColor, &helpHighlightColor, &helpTextColor, &helpDimColor, &helpUrlColor}
	saved := make([]color.Color, len(vars))
	for i, v := range vars {
		saved[i] = *v
	}
	t.Cleanup(func() {
		for i, v := range vars {
			*v = saved[i]
		}
	})
	values := []string{"14", "11", "10", "15", "8", "12"}
	for i, v := range vars {
		*v = lipgloss.Color(values[i])
	}
}

func m1HelpFlags() *flag.FlagSet {
	fs := flag.NewFlagSet("m1", flag.ContinueOnError)
	fs.Bool("v", false, "short bool flag")
	fs.Bool("verbose", false, "long bool flag")
	fs.String("name", "", "a string flag")
	fs.String("mode", "fast", "a string flag with a default")
	fs.Int("n", 3, "short int flag")
	fs.Duration("wait", time.Second, "usage over\ntwo lines")
	fs.String("file", "", "read the `path` to load")
	return fs
}

func TestChar_M1_RenderColorfulHelp(t *testing.T) {
	m1KeepHelpColors(t)
	for _, c := range []struct {
		name string
		fs   *flag.FlagSet
	}{
		{"flags", m1HelpFlags()},
		{"no_flags", flag.NewFlagSet("empty", flag.ContinueOnError)},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := renderColorfulHelp(c.fs)
			compareWithGolden(t, "char_m1_render_colorful_help_"+c.name, got)
			compareWithGolden(t, "char_m1_render_colorful_help_"+c.name+"_stripped", stripANSI(got))
		})
	}
}

func TestChar_M1_RenderColorfulHelpUsesHelpColors(t *testing.T) {
	m1KeepHelpColors(t)
	helpTitleColor = lipgloss.Color("#010203")
	helpSectionColor = lipgloss.Color("#040506")
	helpHighlightColor = lipgloss.Color("#070809")
	helpTextColor = lipgloss.Color("#0a0b0c")
	helpDimColor = lipgloss.Color("#0d0e0f")
	helpUrlColor = lipgloss.Color("#101112")
	compareWithGolden(t, "char_m1_render_colorful_help_custom_colors", renderColorfulHelp(m1HelpFlags()))
}

type m1ArgoCase struct {
	name     string
	yaml     string
	override bool
	env      bool
}

func m1ArgoYAMLFor(server, serverOpts, user string) string {
	return "contexts:\n  - name: main\n    server: " + server + "\n    user: main-user\n" +
		"servers:\n  - server: " + server + "\n" + serverOpts +
		"users:\n  - name: main-user\n" + user +
		"current-context: main\n"
}

func m1DescribeArgoResult(server interface{ String() string }, err error) string {
	switch e := err.(type) {
	case nil:
		return "server: " + server.String()
	case *PortForwardModeError:
		return fmt.Sprintf("error %T token=%q: %v", e, e.Token, e)
	default:
		return fmt.Sprintf("error %T: %v", e, e)
	}
}

func m1LoadArgo(t *testing.T, c m1ArgoCase) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if c.yaml != "" {
		if err := os.WriteFile(path, []byte(c.yaml), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	override := ""
	if c.override {
		override = path
	}
	if c.env {
		t.Setenv("ARGOCD_CONFIG", path)
	}
	server, err := loadArgoConfig(override)
	if (server == nil) == (err == nil) {
		t.Fatalf("%s: server %v with err %v", c.name, server, err)
	}
	got := m1DescribeArgoResult(m1ServerString{server}, err)
	got = strings.ReplaceAll(got, dir, "<dir>")
	return strings.ReplaceAll(got, testHome, "<home>")
}

type m1ServerString struct{ s interface{} }

func (m m1ServerString) String() string { return fmt.Sprintf("%+v", m.s) }

func m1ArgoCases() []m1ArgoCase {
	const host = "argocd.example.com"
	const token = "    auth-token: tok-main\n"
	plain := "    plain-text: true\n"
	core := "    core: true\n"
	return []m1ArgoCase{
		{name: "override path, plain text server", yaml: m1ArgoYAMLFor(host, plain, token), override: true},
		{name: "override path, https server with options", yaml: m1ArgoYAMLFor(host+":8443", "    insecure: true\n    grpc-web-root-path: /argo\n", token), override: true},
		{name: "override path wins over ARGOCD_CONFIG", yaml: m1ArgoYAMLFor(host, plain, token), override: true, env: true},
		{name: "ARGOCD_CONFIG when no override", yaml: m1ArgoYAMLFor("env.example.com", plain, token), env: true},
		{name: "default path when no override and no env"},
		{name: "override path missing", override: true},
		{name: "ARGOCD_CONFIG missing", env: true},
		{name: "unparsable yaml", yaml: "contexts: [\n", override: true},
		{name: "port-forward with token", yaml: m1ArgoYAMLFor("port-forward", plain, token), override: true},
		{name: "port-forward without token", yaml: m1ArgoYAMLFor("port-forward", plain, ""), override: true},
		{name: "port-forward without user", yaml: strings.Replace(m1ArgoYAMLFor("port-forward", plain, token), "    user: main-user\n", "", 1), override: true},
		{name: "core without token", yaml: m1ArgoYAMLFor(host, core, ""), override: true},
		{name: "core with token", yaml: m1ArgoYAMLFor(host, core, token), override: true},
		{name: "core with unknown user", yaml: strings.Replace(m1ArgoYAMLFor(host, core, token), "  - name: main-user\n", "  - name: other-user\n", 1), override: true},
		{name: "core without user", yaml: strings.Replace(m1ArgoYAMLFor(host, core, token), "    user: main-user\n", "", 1), override: true},
		{name: "not core without token", yaml: m1ArgoYAMLFor(host, plain, ""), override: true},
		{name: "no current context", yaml: strings.Replace(m1ArgoYAMLFor(host, core, ""), "current-context: main\n", "", 1), override: true},
		{name: "server missing from servers", yaml: strings.Replace(m1ArgoYAMLFor(host, core, ""), "  - server: "+host+"\n", "  - server: other.example.com\n", 1), override: true},
	}
}

func TestChar_M1_LoadArgoConfig(t *testing.T) {
	var out strings.Builder
	for _, c := range m1ArgoCases() {
		t.Run(c.name, func(t *testing.T) {
			out.WriteString("=== " + c.name + "\n" + m1LoadArgo(t, c) + "\n")
		})
	}
	compareWithGolden(t, "char_m1_load_argo_config", out.String())
}
