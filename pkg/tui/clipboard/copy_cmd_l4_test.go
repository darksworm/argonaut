package clipboard

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const l4OSC52Hello = "\x1b]52;c;aGVsbG8=\x07"

func l4Messages(cmd tea.Cmd) []tea.Msg {
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}
	var out []tea.Msg
	for _, c := range batch {
		out = append(out, l4Messages(c)...)
	}
	return out
}

func l4Same(t *testing.T, got []tea.Msg, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("messages = %q, want %q", got, want)
	}
	for i, msg := range got {
		if text := fmt.Sprintf("%+v", msg); text != want[i] {
			t.Errorf("message %d = %q, want %q", i, text, want[i])
		}
	}
}

func TestL4_CopyPrefersTheNativeClipboardOverOSC52(t *testing.T) {
	dir := p14Env(t)
	p14Fake(t, dir+"/xclip", 0)
	l4Same(t, l4Messages(CopyCmd("hello")), "{Success:true Text:hello Method:native}")
	if got := p14Read(t, dir+"/xclip.stdin"); got != "hello" {
		t.Errorf("xclip got %q", got)
	}
}

func TestL4_OSC52CopyCountsAsSuccessBecauseTheTerminalNeverAnswers(t *testing.T) {
	p14Env(t)
	l4Same(t, l4Messages(CopyCmd("hello")),
		"{messageBody:"+l4OSC52Hello+"}",
		"{Success:true Text:hello Method:osc52}")
}

func TestL4_CopyWithOSC52SendsOnlyTheEscapeSequence(t *testing.T) {
	l4Same(t, l4Messages(CopyWithOSC52("hello")), "{messageBody:"+l4OSC52Hello+"}")
}
