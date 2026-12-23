package main

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

const changelogURL = "https://raw.githubusercontent.com/darksworm/argonaut/refs/heads/main/CHANGELOG.md"

func (m *Model) fetchChangelog() tea.Cmd {
	return func() tea.Msg {
		logger := cblog.With("component", "changelog")
		logger.Info("Fetching changelog")

		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Get(changelogURL)
		if err != nil {
			logger.Error("Failed to fetch changelog", "err", err)
			return model.ChangelogLoadedMsg{
				Content: "",
				Error:   fmt.Errorf("network error: %w", err),
			}
		}
		defer resp.Body.Close()

		return readChangelogResponse(logger, resp)
	}
}

func readChangelogResponse(logger *cblog.Logger, resp *http.Response) model.ChangelogLoadedMsg {
	if resp.StatusCode != http.StatusOK {
		logger.Error("Changelog fetch returned non-200", "status", resp.StatusCode)
		return model.ChangelogLoadedMsg{
			Content: "",
			Error:   fmt.Errorf("HTTP %d - changelog unavailable", resp.StatusCode),
		}
	}

	limitedReader := io.LimitReader(resp.Body, 1*1024*1024)
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		logger.Error("Failed to read changelog", "err", err)
		return model.ChangelogLoadedMsg{
			Content: "",
			Error:   fmt.Errorf("read error: %w", err),
		}
	}

	logger.Info("Changelog fetched successfully", "size", len(body))
	return model.ChangelogLoadedMsg{
		Content: string(body),
		Error:   nil,
	}
}

func FormatChangelog(content string) string {
	var result strings.Builder
	lines := strings.Split(content, "\n")
	f := newChangelogFormatter()

	prevWasEmpty := false
	for _, line := range lines {
		formatted, empty := f.formatLine(line)
		if empty && prevWasEmpty {
			continue
		}
		prevWasEmpty = empty
		result.WriteString(formatted + "\n")
	}

	return result.String()
}

type changelogFormatter struct {
	h1Style, h2Style, h3Style, bulletStyle, linkStyle, textStyle lipgloss.Style
	linkRe, codeRe, boldRe                                       *regexp.Regexp
}

func newChangelogFormatter() changelogFormatter {
	return changelogFormatter{
		h1Style:     lipgloss.NewStyle().Foreground(cyanBright).Bold(true),
		h2Style:     lipgloss.NewStyle().Foreground(yellowBright).Bold(true),
		h3Style:     lipgloss.NewStyle().Foreground(syncedColor).Bold(true),
		bulletStyle: lipgloss.NewStyle().Foreground(cyanBright),
		linkStyle:   lipgloss.NewStyle().Foreground(magentaBright).Underline(true),
		textStyle:   lipgloss.NewStyle().Foreground(whiteBright),
		linkRe:      regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`),
		codeRe:      regexp.MustCompile("`([^`]+)`"),
		boldRe:      regexp.MustCompile(`\*\*([^*]+)\*\*`),
	}
}

func (f changelogFormatter) formatLine(line string) (formatted string, empty bool) {
	trimmed := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(trimmed, "# "):
		return f.h1Style.Render(strings.TrimPrefix(trimmed, "# ")), false
	case strings.HasPrefix(trimmed, "## "):
		version := f.linkRe.ReplaceAllString(strings.TrimPrefix(trimmed, "## "), "$1")
		return "\n" + f.h2Style.Render(version), false
	case strings.HasPrefix(trimmed, "### "):
		return "  " + f.h3Style.Render(strings.TrimPrefix(trimmed, "### ")), false
	case strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "- "):
		item := f.formatInline(trimmed[2:])
		return "    " + f.bulletStyle.Render("•") + " " + item, false
	case trimmed == "":
		return "", true
	default:
		return f.formatInline(line), false
	}
}

func (f changelogFormatter) formatInline(text string) string {
	return processInlineFormatting(text, f.linkRe, f.codeRe, f.boldRe, f.linkStyle, f.textStyle)
}

func processInlineFormatting(text string, linkRe, codeRe, boldRe *regexp.Regexp, linkStyle, textStyle lipgloss.Style) string {
	text = styleRegexGroup(text, linkRe, linkStyle)

	text = styleRegexGroup(text, boldRe, textStyle.Bold(true))

	codeStyle := lipgloss.NewStyle().Background(mutedBG).Foreground(whiteBright)
	return styleRegexGroup(text, codeRe, codeStyle)
}

func styleRegexGroup(text string, re *regexp.Regexp, style lipgloss.Style) string {
	return re.ReplaceAllStringFunc(text, func(match string) string {
		parts := re.FindStringSubmatch(match)
		if len(parts) >= 2 {
			return style.Render(parts[1])
		}
		return match
	})
}
