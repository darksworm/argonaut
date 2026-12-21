//go:build unix

package main

import (
	"fmt"
	"strings"
	"testing"
)

func m2Bar(rows, cols int) string {
	pad := cols - 15 - 13
	if pad < 1 {
		pad = 1
	}
	return fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[2K\x1b[48;5;31;97m Argonaut » k9s%s:q to return \x1b[0m\x1b8", rows, strings.Repeat(" ", pad))
}

func TestChar_M2_InjectStatusBarExactBytes(t *testing.T) {
	bar := m2Bar(24, 80)
	cases := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"plain text", "Hello World", "Hello World"},
		{"clear screen", "\x1b[2J", "\x1b[2J" + bar},
		{"cursor home", "\x1b[H", bar + "\x1b[H"},
		{"cursor home explicit", "\x1b[;H", bar + "\x1b[;H"},
		{"cursor 1;1", "\x1b[1;1H", bar + "\x1b[1;1H"},
		{"clear then home", "\x1b[2J\x1b[H", "\x1b[2J" + bar + bar + "\x1b[H"},
		{"text around boundaries", "a\x1b[2Jb\x1b[1;1Hc\x1b[;Hd\x1b[He", "a\x1b[2J" + bar + "b" + bar + "\x1b[1;1Hc" + bar + "\x1b[;Hd" + bar + "\x1b[He"},
		{"boundary at the very end", "xy\x1b[H", "xy" + bar + "\x1b[H"},
		{"clear at the very end", "xy\x1b[2J", "xy\x1b[2J" + bar},
		{"truncated clear", "x\x1b[2", "x\x1b[2"},
		{"truncated home", "x\x1b[", "x\x1b["},
		{"truncated 1;1", "\x1b[1;1", "\x1b[1;1"},
		{"other cursor moves pass", "\x1b[2;1H\x1b[K\x1b[2K", "\x1b[2;1H\x1b[K\x1b[2K"},
		{"lone escape", "\x1b", "\x1b"},
		{"repeated homes", "\x1b[H\x1b[H", bar + "\x1b[H" + bar + "\x1b[H"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := string(injectStatusBarAtFrameBoundaries([]byte(c.in), 24, 80, K9sResourceParams{Kind: "Pod", Name: "p", Namespace: "ns", Context: "ctx"}))
			if got != c.want {
				t.Fatalf("\n got: %q\nwant: %q", got, c.want)
			}
		})
	}
}

func TestChar_M2_InjectStatusBarSizes(t *testing.T) {
	cases := []struct{ rows, cols int }{{40, 120}, {3, 10}, {2, 28}, {30, 29}, {1, 1}}
	for _, c := range cases {
		got := string(injectStatusBarAtFrameBoundaries([]byte("\x1b[H"), c.rows, c.cols, K9sResourceParams{}))
		if want := m2Bar(c.rows, c.cols) + "\x1b[H"; got != want {
			t.Fatalf("%dx%d\n got: %q\nwant: %q", c.rows, c.cols, got, want)
		}
	}
}

func TestChar_M2_OpenK9sMissingWithoutProgram(t *testing.T) {
	t.Setenv("ARGONAUT_K9S_COMMAND", "/nonexistent/m2-k9s")
	m := s0Model()
	cmd := m.openK9s(K9sResourceParams{Kind: "Pod", Namespace: "ns", Name: "p", Context: "ctx"})
	if cmd == nil {
		t.Fatal("openK9s returned no command")
	}
	msg, ok := cmd().(k9sDoneMsg)
	if !ok {
		t.Fatalf("want k9sDoneMsg, got %T", msg)
	}
	if msg.Err == nil || msg.Err.Error() != "k9s not found in PATH" {
		t.Fatalf("err: %v", msg.Err)
	}
}
