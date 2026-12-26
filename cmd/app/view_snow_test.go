package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

const snowyLogoTopRow = "   _____      *        .          *        .        __   "

var (
	christmasEve = time.Date(2026, time.December, 24, 18, 0, 0, 0, time.Local)

	bannerWidths = []int{80, 120, 200}
	bannerSizes  = bannerSizesFor(bannerWidths)
)

const logoOrNarrowHeight, compactHeight = 30, 20

func bannerSizesFor(widths []int) []v9Size {
	var sizes []v9Size
	for _, cols := range widths {
		sizes = append(sizes, v9Size{cols, logoOrNarrowHeight}, v9Size{cols, compactHeight})
	}
	return sizes
}

func bannerModelOn(day time.Time, cols, rows int) *Model {
	m := v9BannerModel(cols, rows)
	m.currentContextName = "prod-ctx"
	m.now = func() time.Time { return day }
	return m
}

func bannerCaseOn(day time.Time, c v9Case, size v9Size) string {
	m := v9BannerModel(size.cols, size.rows)
	m.now = func() time.Time { return day }
	c.setup(m)
	return m.renderBanner()
}

func withoutSnow(banner string) string {
	bareTopRow := "   _____" + strings.Repeat(" ", 43) + " __   "
	plain := strings.Replace(stripANSI(banner), snowyLogoTopRow, bareTopRow, 1)
	return strings.ReplaceAll(plain, "* Argonaut", "  Argonaut")
}

type seasonDay struct {
	name  string
	day   time.Time
	snowy bool
}

func seasonDays() []seasonDay {
	aheadOfUTC := time.FixedZone("UTC+14", 14*60*60)
	behindUTC := time.FixedZone("UTC-11", -11*60*60)
	return []seasonDay{
		{"last second of 30 November", time.Date(2026, time.November, 30, 23, 59, 59, 0, time.Local), false},
		{"first second of 1 December", time.Date(2026, time.December, 1, 0, 0, 0, 0, time.Local), true},
		{"new year's eve", time.Date(2026, time.December, 31, 23, 59, 59, 0, time.Local), true},
		{"new year's day", time.Date(2027, time.January, 1, 0, 0, 0, 0, time.Local), true},
		{"last second of 6 January", time.Date(2027, time.January, 6, 23, 59, 59, 0, time.Local), true},
		{"first second of 7 January", time.Date(2027, time.January, 7, 0, 0, 0, 0, time.Local), false},
		{"a 5th outside winter", time.Date(2027, time.February, 5, 12, 0, 0, 0, time.Local), false},
		{"1 December ahead of UTC", time.Date(2026, time.December, 1, 0, 30, 0, 0, aheadOfUTC), true},
		{"7 January ahead of UTC", time.Date(2027, time.January, 7, 0, 30, 0, 0, aheadOfUTC), false},
		{"30 November behind UTC", time.Date(2026, time.November, 30, 23, 30, 0, 0, behindUTC), false},
		{"6 January behind UTC", time.Date(2027, time.January, 6, 23, 30, 0, 0, behindUTC), true},
	}
}

func TestHeaderSnowsFromTheFirstOfDecemberToTheSixthOfJanuaryInLocalTime(t *testing.T) {
	v9PinTheme(t)
	for _, size := range bannerSizes {
		bare := bannerModelOn(midsummerNoon, size.cols, size.rows).renderBanner()
		for _, tc := range seasonDays() {
			got := bannerModelOn(tc.day, size.cols, size.rows).renderBanner()
			if snowy := got != bare; snowy != tc.snowy {
				t.Errorf("%s at %dx%d: snowy = %v, want %v:\n%s", tc.name, size.cols, size.rows, snowy, tc.snowy, stripANSI(got))
			}
		}
	}
}

func TestWideHeaderHasStillFlakesInTheGapOfTheLogo(t *testing.T) {
	v9PinTheme(t)
	for _, cols := range []int{120, 200} {
		banner := stripANSI(bannerModelOn(christmasEve, cols, logoOrNarrowHeight).renderBanner())
		topRow, _, _ := strings.Cut(banner, "\n")
		if !strings.HasSuffix(topRow, snowyLogoTopRow) {
			t.Errorf("%d columns: top row %q does not end with %q", cols, topRow, snowyLogoTopRow)
		}
		aMomentLater := bannerModelOn(christmasEve.Add(1500*time.Millisecond), cols, logoOrNarrowHeight).renderBanner()
		if stripANSI(aMomentLater) != banner {
			t.Errorf("%d columns: the flakes moved:\n%s", cols, stripANSI(aMomentLater))
		}
	}
}

func TestHeaderWithoutTheLogoHasOneStarInTheBadge(t *testing.T) {
	v9PinTheme(t)
	appVersion = "2.21.0"
	for _, size := range []v9Size{{80, logoOrNarrowHeight}, {80, compactHeight}, {200, compactHeight}} {
		banner := stripANSI(bannerModelOn(christmasEve, size.cols, size.rows).renderBanner())
		if strings.Count(banner, "*") != 1 || !strings.Contains(banner, " * Argonaut 2.21.0 ") {
			t.Errorf("%dx%d: want 1 star in the badge:\n%s", size.cols, size.rows, banner)
		}
	}
}

func TestTheBadgeKeepsItsColoursWithTheStar(t *testing.T) {
	v9PinTheme(t)
	for _, rows := range []int{logoOrNarrowHeight, compactHeight} {
		bareBadge := bannerModelOn(midsummerNoon, 80, rows).renderHeaderBadge().plain
		starredBadge := strings.Replace(bareBadge, "Argonaut", "* Argonaut", 1)
		if banner := bannerModelOn(christmasEve, 80, rows).renderBanner(); !strings.Contains(banner, starredBadge) {
			t.Errorf("80x%d: banner %q does not hold the badge %q", rows, banner, starredBadge)
		}
	}
}

func TestSnowOnlyFillsEmptyCellsOfTheHeader(t *testing.T) {
	v9PinTheme(t)
	var everyWidth []int
	for cols := 10; cols <= 210; cols++ {
		everyWidth = append(everyWidth, cols)
	}
	for _, c := range append(v9CompactCases(), v9BannerCases...) {
		for _, size := range bannerSizesFor(everyWidth) {
			bare := bannerCaseOn(midsummerNoon, c, size)
			snowy := bannerCaseOn(christmasEve, c, size)
			if withoutSnow(snowy) != stripANSI(bare) {
				t.Fatalf("%s at %dx%d: snow changes the text or the size:\n%s\nwant:\n%s", c.name, size.cols, size.rows, stripANSI(snowy), stripANSI(bare))
			}
		}
	}
}

func TestBadgeStarNeedsItsOwnCellsAndASpaceBeforeIt(t *testing.T) {
	v9PinTheme(t)
	short := v9All(v9Context("ctx"), v9Scopes([]string{"cls"}, []string{"ns"}, []string{"proj"}))
	const sideMargins, badge, starAndSpaces = 2, len(" Argonaut  "), 3
	for _, layout := range []struct {
		name string
		rows int
		left string
	}{
		{"compact", compactHeight, " ctx > cls > ns > proj"},
		{"compact in 2 lines", compactHeight, " ctx > cls"},
		{"narrow", logoOrNarrowHeight, "Namespace: ns  "},
	} {
		for spare := range 6 {
			size := v9Size{sideMargins + len(layout.left) + badge + spare, layout.rows}
			banner := stripANSI(bannerCaseOn(christmasEve, v9Case{layout.name, short}, size))
			if got, want := strings.Contains(banner, "*"), spare >= starAndSpaces; got != want {
				t.Errorf("%s with %d spare cells: star = %v, want %v:\n%s", layout.name, spare, got, want, banner)
			}
		}
	}
}

func TestOneConfigLineKeepsTheHeaderBareInTheSeason(t *testing.T) {
	v9PinTheme(t)
	off := false
	for _, size := range bannerSizes {
		m := bannerModelOn(christmasEve, size.cols, size.rows)
		m.config.Appearance.SeasonalLogo = &off
		bare := bannerModelOn(midsummerNoon, size.cols, size.rows).renderBanner()
		if got := m.renderBanner(); got != bare {
			t.Errorf("%dx%d: got %q, want %q", size.cols, size.rows, got, bare)
		}
	}
}

func TestFlakesAreReadableAndNeverAStatusColourInAnyTheme(t *testing.T) {
	charKeepTheme(t)
	const readableAgainstTheThemeBackground = 3.0
	for _, name := range theme.Names() {
		p := theme.FromName(name)
		applyTheme(p)
		flakes := lipgloss.NewStyle().Foreground(p.Text).Render(snowyLogoTopRow[len("   _____") : len(snowyLogoTopRow)-len(" __   ")])
		if logo := bannerModelOn(christmasEve, 120, logoOrNarrowHeight).renderAsciiLogo(); !strings.Contains(logo, flakes) {
			t.Errorf("%s: the flakes do not have the text colour of the theme: %q", name, logo)
		}
		for role, status := range map[string]any{"success": p.Success, "danger": p.Danger, "warning": p.Warning, "progress": p.Progress} {
			if p.Text == status {
				t.Errorf("%s: the flakes have the %s colour", name, role)
			}
		}
		if ratio := contrastRatio(p.Text, p.DarkBG); ratio < readableAgainstTheThemeBackground {
			t.Errorf("%s: flakes have a contrast of %.1f, want at least %.1f", name, ratio, readableAgainstTheThemeBackground)
		}
	}
}

func TestScreensGetNoSnowBelowTheHeader(t *testing.T) {
	v9PinTheme(t)
	for name, render := range map[string]func(*Model) string{
		"app list":         (*Model).renderMainLayout,
		"login":            (*Model).renderAuthRequiredView,
		"error":            (*Model).renderErrorView,
		"connection error": (*Model).renderConnectionErrorView,
	} {
		for _, cols := range bannerWidths {
			t.Run(fmt.Sprintf("%s at %d columns", name, cols), func(t *testing.T) {
				snowy, bare := bannerModelOn(christmasEve, cols, logoOrNarrowHeight), bannerModelOn(midsummerNoon, cols, logoOrNarrowHeight)
				headerLines := countLines(bare.renderBanner())
				got := strings.Split(render(snowy), "\n")[headerLines:]
				want := strings.Split(render(bare), "\n")[headerLines:]
				if strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Errorf("got:\n%s\nwant:\n%s", stripANSI(strings.Join(got, "\n")), stripANSI(strings.Join(want, "\n")))
				}
			})
		}
	}
}

func TestTheGreyDiffLoadingBadgeHasNoStar(t *testing.T) {
	v9PinTheme(t)
	m := bannerModelOn(christmasEve, 80, logoOrNarrowHeight)
	m.state.Diff = &model.DiffState{Loading: true}
	if badge := m.diffLoadingBadgeOverlayLayers()[0].GetContent(); strings.Contains(badge, "*") {
		t.Errorf("the grey badge has a star: %q", stripANSI(badge))
	}
}
