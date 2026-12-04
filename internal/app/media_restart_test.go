package app

import (
	"testing"
	"time"

	"github.com/xuekeven/weibo-assistant/internal/store"
)

func TestImageForbiddenRestartCooldownSurvivesProcessRestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)
	first, err := reserveImageForbiddenRestart(dir, now)
	if err != nil || !first {
		t.Fatalf("first 403 should reserve restart: allowed=%v err=%v", first, err)
	}
	second, err := reserveImageForbiddenRestart(dir, now.Add(5*time.Minute))
	if err != nil || second {
		t.Fatalf("403 inside cooldown must not restart: allowed=%v err=%v", second, err)
	}
	third, err := reserveImageForbiddenRestart(dir, now.Add(imageForbiddenRestartCooldown))
	if err != nil || !third {
		t.Fatalf("403 after cooldown should restart: allowed=%v err=%v", third, err)
	}
}

func TestImageForbiddenRestartsOnlyAfterThreeRetries(t *testing.T) {
	for attempt := 1; attempt <= 4; attempt++ {
		want := attempt == 4
		if got := shouldRestartAfterImageForbidden(attempt); got != want {
			t.Fatalf("attempt %d: restart=%v, want %v", attempt, got, want)
		}
	}
}

func TestImageForbiddenCountResetsAfterDifferentError(t *testing.T) {
	for _, test := range []struct {
		job  store.MediaResolutionJob
		want int
	}{
		{store.MediaResolutionJob{AttemptCount: 1}, 1},
		{store.MediaResolutionJob{AttemptCount: 3, LastError: "weibo image metadata returned HTTP 403"}, 3},
		{store.MediaResolutionJob{AttemptCount: 4, LastError: "request timed out"}, 1},
	} {
		if got := consecutiveImageForbiddenAttempts(test.job); got != test.want {
			t.Fatalf("job=%+v: consecutive 403 attempts=%d, want %d", test.job, got, test.want)
		}
	}
}
