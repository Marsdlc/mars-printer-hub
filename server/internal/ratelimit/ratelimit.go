// Package ratelimit 限制同一对象在一段时间内的操作次数，数据只在内存中。
package ratelimit

import (
	"sync"
	"time"
)

// Rule 表示 Period 内最多 Limit 次，令牌匀速恢复，与 Bucket4j 的 greedy 方式相同。
type Rule struct {
	Limit  int
	Period time.Duration
}

// Limiter 按键限流，必须同时满足所有规则。
type Limiter[K comparable] struct {
	rules []Rule

	mu      sync.Mutex
	buckets map[K]*bucket
	cleaned time.Time
}

type bucket struct {
	tokens []float64
	time   time.Time
}

func New[K comparable](rules ...Rule) *Limiter[K] {
	return &Limiter[K]{rules: rules, buckets: map[K]*bucket{}, cleaned: time.Now()}
}

// Allow 消耗一次机会，超过限制时返回 false，且不消耗。
func (l *Limiter[K]) Allow(key K) bool { return l.allow(key, time.Now()) }

func (l *Limiter[K]) allow(key K, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clean(now)
	b := l.buckets[key]
	if b == nil {
		b = &bucket{make([]float64, len(l.rules)), now}
		for i, rule := range l.rules {
			b.tokens[i] = float64(rule.Limit)
		}
		l.buckets[key] = b
	}
	allowed := true
	for i, rule := range l.rules {
		b.tokens[i] = min(float64(rule.Limit), b.tokens[i]+float64(rule.Limit)*float64(now.Sub(b.time))/float64(rule.Period))
		allowed = allowed && b.tokens[i] >= 1
	}
	b.time = now
	if allowed {
		for i := range b.tokens {
			b.tokens[i]--
		}
	}
	return allowed
}

// clean 删除已经完全恢复的记录，避免占用越来越多。
func (l *Limiter[K]) clean(now time.Time) {
	var longest time.Duration
	for _, rule := range l.rules {
		longest = max(longest, rule.Period)
	}
	if now.Sub(l.cleaned) < longest {
		return
	}
	l.cleaned = now
	for key, b := range l.buckets {
		if now.Sub(b.time) >= longest {
			delete(l.buckets, key)
		}
	}
}
