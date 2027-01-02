package github

import (
	"context"
	"fmt"
	"sync"
)

// keyedLock lets one caller at a time ask GitHub for a thing that is kept
// afterwards, so that reads at the same time send no more calls than one after
// another. Another key waits for nothing. The zero value is ready.
type keyedLock struct {
	mu   sync.Mutex
	held map[string]chan struct{}
}

// lock waits for the key, or until ctx ends, and returns what frees it.
func (l *keyedLock) lock(ctx context.Context, key string) (func(), error) {
	l.mu.Lock()
	if l.held == nil {
		l.held = map[string]chan struct{}{}
	}
	slot := l.held[key]
	if slot == nil {
		slot = make(chan struct{}, 1)
		l.held[key] = slot
	}
	l.mu.Unlock()
	select {
	case slot <- struct{}{}:
		return func() { <-slot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// rememberedOnce is rememberedMet for one caller at a time per requirement:
// issues of several repositories can name the same one, and the first answer
// saves the others the calls that count against the quota.
func (rq *Requirements) rememberedOnce(ctx context.Context, r named) (bool, error) {
	unlock, err := rq.asking.lock(ctx, fmt.Sprintf("requirement %s %q %d", r.repo, r.milestone, r.feature))
	if err != nil {
		return false, err
	}
	defer unlock()
	return rq.rememberedMet(ctx, r)
}
