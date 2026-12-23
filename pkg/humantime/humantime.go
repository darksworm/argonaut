package humantime

import (
	"fmt"
	"time"
)

func AgoLong(t, now time.Time) string {
	elapsed := now.Sub(t)
	if elapsed < 0 {
		elapsed = 0
	}
	var n int
	var unit string
	switch {
	case elapsed >= 24*time.Hour:
		n, unit = int(elapsed.Hours()/24), "day"
	case elapsed >= time.Hour:
		n, unit = int(elapsed.Hours()), "hour"
	case elapsed >= time.Minute:
		n, unit = int(elapsed.Minutes()), "minute"
	default:
		n, unit = int(elapsed.Seconds()), "second"
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s ago", n, unit)
}

func Duration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
}

func Age(t, now time.Time) string {
	elapsed := now.Sub(t)
	if elapsed < 0 {
		elapsed = 0
	}
	switch {
	case elapsed >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(elapsed.Hours()/24))
	case elapsed >= time.Hour:
		return fmt.Sprintf("%dh", int(elapsed.Hours()))
	case elapsed >= time.Minute:
		return fmt.Sprintf("%dm", int(elapsed.Minutes()))
	default:
		return fmt.Sprintf("%ds", int(elapsed.Seconds()))
	}
}

func Ago(t, now time.Time) string {
	return Age(t, now) + " ago"
}
