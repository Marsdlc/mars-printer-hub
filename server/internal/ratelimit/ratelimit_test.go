package ratelimit

import (
	"testing"
	"time"
)

func TestAllow(t *testing.T) {
	limiter := New[string](Rule{1, time.Minute}, Rule{3, time.Hour})
	now := time.Now()
	for i, step := range []struct {
		key  string
		wait time.Duration
		want bool
	}{
		{"a", 0, true}, {"a", time.Second, false}, {"b", 0, true},
		{"a", time.Minute, true}, {"a", time.Minute, true}, {"a", time.Minute, false}, // 每小时 3 次
		{"a", 20 * time.Minute, true},
	} {
		now = now.Add(step.wait)
		if got := limiter.allow(step.key, now); got != step.want {
			t.Errorf("第 %d 步：%v", i+1, got)
		}
	}
	limiter.allow("c", now.Add(3*time.Hour))
	if len(limiter.buckets) != 1 {
		t.Errorf("过期记录没有清理：%d", len(limiter.buckets))
	}
}
