package cron

import (
	"testing"
	"time"
)

func TestInQuietHoursSupportsCrossMidnight(t *testing.T) {
	schedule := CronSchedule{QuietStart: "22:00", QuietEnd: "06:00"}
	for _, tc := range []struct {
		hour int
		want bool
	}{
		{21, false}, {22, true}, {23, true}, {0, true}, {5, true}, {6, false},
	} {
		now := time.Date(2026, 12, 6, tc.hour, 30, 0, 0, time.UTC)
		if got := InQuietHours(schedule, now); got != tc.want {
			t.Errorf("hour %d: InQuietHours = %v, want %v", tc.hour, got, tc.want)
		}
	}
}
