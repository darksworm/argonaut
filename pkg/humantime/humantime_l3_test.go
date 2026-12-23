package humantime

import (
	"testing"
	"time"
)

func TestL3_AFullUnitIsShownInTheLargerUnit(t *testing.T) {
	cases := []struct {
		elapsed                time.Duration
		age, agoLong, duration string
	}{
		{time.Minute - time.Second, "59s", "59 seconds ago", "59s"},
		{time.Minute, "1m", "1 minute ago", "1m0s"},
		{time.Hour - time.Second, "59m", "59 minutes ago", "59m59s"},
		{time.Hour, "1h", "1 hour ago", "1h0m"},
		{24*time.Hour - time.Second, "23h", "23 hours ago", "23h59m"},
		{24 * time.Hour, "1d", "1 day ago", "24h0m"},
	}
	for _, tc := range cases {
		at := now.Add(-tc.elapsed)
		if age, agoLong, duration := Age(at, now), AgoLong(at, now), Duration(tc.elapsed); age != tc.age || agoLong != tc.agoLong || duration != tc.duration {
			t.Errorf("%v: got %q, %q, %q, want %q, %q, %q", tc.elapsed, age, agoLong, duration, tc.age, tc.agoLong, tc.duration)
		}
	}
}
