package main

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

const (
	flakesInTheLogoGap = "      *        .          *        .       "
	logoGapWidth       = len(flakesInTheLogoGap)
)

func (m *Model) renderLogoGap() string {
	if !m.headerIsSnowy() {
		return strings.Repeat(" ", logoGapWidth)
	}
	return lipgloss.NewStyle().Foreground(whiteBright).Render(flakesInTheLogoGap)
}

type headerBadge struct {
	plain, seasonal string
}

func (m *Model) renderHeaderBadge() headerBadge {
	style, text := smallBadgeStyle(false), smallBadgeText(m.state.Terminal.Cols >= 72)
	plain := style.Render(text) + " "
	if !m.headerIsSnowy() {
		return headerBadge{plain: plain, seasonal: plain}
	}
	return headerBadge{plain: plain, seasonal: style.Render("* "+text) + " "}
}

func (b headerBadge) thatFitsBeside(left string, total int) string {
	if lipgloss.Width(left)+1+lipgloss.Width(b.seasonal) > total {
		return b.plain
	}
	return b.seasonal
}

func (m *Model) headerIsSnowy() bool {
	return m.config.IsSeasonalLogoEnabled() && isSnowSeason(m.now())
}

func isSnowSeason(day time.Time) bool {
	return day.Month() == time.December || day.Month() == time.January && day.Day() <= 6
}
