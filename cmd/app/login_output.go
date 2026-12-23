package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
)

const longestArgocdLine = 64 * 1024

var (
	loginLinkLine  = regexp.MustCompile(`^Performing \S+ flow login: (https?://\S+)`)
	fatalTextLines = []*regexp.Regexp{
		regexp.MustCompile(`level=fatal msg="(.*)"`),
		regexp.MustCompile(`^FATA\[\d+\]\s*(.+)`),
	}
)

type argocdOutput struct {
	link chan string

	mu        sync.Mutex
	pending   []byte
	linkFound bool
	reason    string
	question  bool
}

func newArgocdOutput() *argocdOutput {
	return &argocdOutput{link: make(chan string, 1)}
}

func (out *argocdOutput) Write(data []byte) (int, error) {
	out.mu.Lock()
	defer out.mu.Unlock()
	out.pending = append(out.pending, data...)
	out.question = out.question || bytes.Contains(out.pending, []byte("(y/n)"))
	for {
		line, rest, complete := bytes.Cut(out.pending, []byte("\n"))
		if !complete {
			break
		}
		out.readLine(strings.TrimSpace(string(line)))
		out.pending = rest
	}
	if len(out.pending) > longestArgocdLine {
		out.pending = nil
	}
	return len(data), nil
}

func (out *argocdOutput) readLine(line string) {
	if match := loginLinkLine.FindStringSubmatch(line); match != nil && !out.linkFound {
		out.linkFound = true
		out.link <- match[1]
	}
	if reason := fatalReasonIn(line); reason != "" {
		out.reason = reason
	}
}

func fatalReasonIn(line string) string {
	var entry struct {
		Level   string `json:"level"`
		Message string `json:"msg"`
	}
	if json.Unmarshal([]byte(line), &entry) == nil && entry.Level == "fatal" {
		return entry.Message
	}
	for _, pattern := range fatalTextLines {
		if match := pattern.FindStringSubmatch(line); match != nil {
			return match[1]
		}
	}
	return ""
}

func (out *argocdOutput) fatalReason() string {
	out.mu.Lock()
	defer out.mu.Unlock()
	return out.reason
}

func (out *argocdOutput) asksTheUser() bool {
	out.mu.Lock()
	defer out.mu.Unlock()
	return out.question
}

func (out *argocdOutput) close() { close(out.link) }
