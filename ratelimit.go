package main

import (
	"sync"
	"time"
)

// rateLimiter has a token bucket for each player: a pat costs one token and tokenIncrement tokens are given back every
// tokenInterval. They are calculated when they are needed, so nothing runs in the background.
type rateLimiter struct {
	now func() time.Time

	mu      sync.Mutex
	config  rateLimitConfig
	buckets map[uuid]bucket
}

type bucket struct {
	tokens int
	// When the tokens were given back the last time
	refilled time.Time
}

func newRateLimiter(config rateLimitConfig) *rateLimiter {
	return &rateLimiter{now: time.Now, config: config, buckets: map[uuid]bucket{}}
}

func (l *rateLimiter) reload(config rateLimitConfig) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.config = config
	if !config.Enabled {
		clear(l.buckets)
	}
}

// tryPat takes one token of the player, returns false if there are none left.
func (l *rateLimiter) tryPat(player uuid) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.config.Enabled {
		return true
	}
	current := l.refill(player)
	if current.tokens <= 0 {
		return false
	}
	current.tokens--
	l.buckets[player] = current
	return true
}

func (l *rateLimiter) availablePats(player uuid) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refill(player).tokens
}

// removeFull forgets everybody who has all tokens, so the map doesn't grow forever.
func (l *rateLimiter) removeFull() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for player := range l.buckets {
		if l.refill(player).tokens == l.config.TokenLimit {
			delete(l.buckets, player)
		}
	}
}

func (l *rateLimiter) refill(player uuid) bucket {
	now := l.now()
	current, ok := l.buckets[player]
	if !ok {
		return bucket{l.config.TokenLimit, now}
	}
	interval := l.config.TokenInterval.duration()
	times := now.Sub(current.refilled) / interval
	missing := l.config.TokenLimit - current.tokens
	// Division instead of multiplication, because the result could be too big
	if missing <= 0 || int64(times) > int64((missing-1)/l.config.TokenIncrement) {
		return bucket{l.config.TokenLimit, now}
	}
	current.tokens += int(times) * l.config.TokenIncrement
	current.refilled = current.refilled.Add(times * interval)
	return current
}
