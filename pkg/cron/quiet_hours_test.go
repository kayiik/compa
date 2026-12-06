package cron

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestInQuietHoursReadsTheScheduleTimeZone(t *testing.T) {
	schedule := CronSchedule{TZ: "America/New_York", QuietStart: "22:00", QuietEnd: "06:00"}
	if !InQuietHours(schedule, time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)) { // 23:00 in New York
		t.Error("23:00 New York should be quiet")
	}
	if InQuietHours(schedule, time.Date(2026, 12, 6, 23, 0, 0, 0, time.UTC)) { // 18:00 in New York
		t.Error("18:00 New York should not be quiet")
	}
}

func TestQuietHoursAreValidated(t *testing.T) {
	for _, tc := range []struct {
		start, end string
		ok         bool
	}{
		{"", "", true}, {"22:00", "06:00", true},
		{"22:00", "", false}, {"25:00", "06:00", false}, {"9:5x", "06:00", false}, {"22:00", "6am", false},
	} {
		err := CronSchedule{Kind: "every", EveryMS: int64Ptr(60_000), QuietStart: tc.start, QuietEnd: tc.end}.Validate()
		if (err == nil) != tc.ok {
			t.Errorf("Validate(%q,%q) = %v, want ok=%v", tc.start, tc.end, err, tc.ok)
		}
	}
}

func TestCheckJobsSkipsJobsDuringQuietHours(t *testing.T) {
	cs, _ := setupService(t, nil)
	var ran atomic.Int32
	cs.SetOnJobContext(func(context.Context, *CronJob) (string, error) {
		ran.Add(1)
		return "", nil
	})
	if err := cs.Start(); err != nil {
		t.Fatal(err)
	}
	defer cs.Stop()

	now := time.Now().UTC()
	quiet := CronSchedule{
		Kind: "every", EveryMS: int64Ptr(60_000), TZ: "UTC",
		QuietStart: now.Add(-time.Hour).Format("15:04"), QuietEnd: now.Add(time.Hour).Format("15:04"),
	}
	job, err := cs.AddJob("quiet", quiet, "m", "", "")
	if err != nil {
		t.Fatal(err)
	}
	cs.mu.Lock()
	cs.findJobLocked(job.ID).State.NextRunAtMS = int64Ptr(now.UnixMilli())
	cs.mu.Unlock()
	cs.checkJobs()
	cs.jobs.Wait()

	got, _ := cs.GetJob(job.ID)
	if ran.Load() != 0 {
		t.Fatal("job ran during quiet hours")
	}
	if got.State.NextRunAtMS == nil || *got.State.NextRunAtMS <= now.UnixMilli() {
		t.Fatalf("skipped job must be rescheduled, next = %v", got.State.NextRunAtMS)
	}
}

func TestInQuietHoursSupportsCrossMidnight(t *testing.T) {
	schedule := CronSchedule{TZ: "UTC", QuietStart: "22:00", QuietEnd: "06:00"}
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
