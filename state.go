package vigilo

import (
	"context"
	"time"
)

// Pause stops every task that is not EvenWhenPaused (schedule:pause). The flag lives in the
// Cache, so it pauses every server that shares it.
func (s *Schedule) Pause(ctx context.Context) error {
	if err := s.cache.Put(ctx, s.key(pauseKey), "1", 0); err != nil {
		return Wrap(CacheFailed, err, "pausing the scheduler")
	}
	return nil
}

// Resume undoes Pause (schedule:continue).
func (s *Schedule) Resume(ctx context.Context) error {
	if err := s.cache.Forget(ctx, s.key(pauseKey)); err != nil {
		return Wrap(CacheFailed, err, "resuming the scheduler")
	}
	return nil
}

// Paused reports whether the scheduler is paused. A cache failure counts as not paused, so an
// outage never silences every task.
func (s *Schedule) Paused(ctx context.Context) bool {
	_, ok, err := s.cache.Get(ctx, s.key(pauseKey))
	if err != nil {
		s.log.Error("vigilo: reading the pause flag", "err", err)
		return false
	}
	return ok
}

// Interrupt tells running `Run` calls to stop before their next sub-minute step; call it after
// a deploy (schedule:interrupt). The signal lasts until the end of the current minute.
func (s *Schedule) Interrupt(ctx context.Context) error {
	now := s.now()
	ttl := now.Truncate(time.Minute).Add(time.Minute).Sub(now)
	if err := s.cache.Put(ctx, s.key(interruptKey), "1", ttl); err != nil {
		return Wrap(CacheFailed, err, "interrupting the scheduler")
	}
	return nil
}

// Interrupted reports whether Interrupt was called during this minute.
func (s *Schedule) Interrupted(ctx context.Context) bool {
	_, ok, err := s.cache.Get(ctx, s.key(interruptKey))
	return err == nil && ok
}

// ClearLocks frees every WithoutOverlapping lock, such as one left by a crash
// (schedule:clear-cache). It returns how many tasks had a lock.
func (s *Schedule) ClearLocks(ctx context.Context) (int, error) {
	cleared := 0
	for _, e := range s.snapshot() {
		if !e.overlap || e.name == "" {
			continue
		}
		key := s.lockKey("vigilo:overlap:", e.name)
		_, held, err := e.lockCache().Get(ctx, key)
		if err != nil {
			return cleared, Wrap(CacheFailed, err, "task %q", e.label())
		}
		if !held {
			continue
		}
		if err := e.lockCache().Forget(ctx, key); err != nil {
			return cleared, Wrap(CacheFailed, err, "task %q", e.label())
		}
		cleared++
	}
	return cleared, nil
}

// Row is one line of List.
type Row struct {
	Name       string
	Expression string
	// RepeatEvery is the sub-minute interval in seconds, 0 for none.
	RepeatEvery int
	NextDue     time.Time
	Timezone    string
}

// List describes every task and when it is next due (schedule:list).
func (s *Schedule) List() ([]Row, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	now := s.now()
	var rows []Row
	for _, e := range s.snapshot() {
		next, err := e.NextRun(now)
		if err != nil {
			return nil, err
		}
		rows = append(rows, Row{Name: e.name, Expression: e.Expression(), RepeatEvery: e.repeat, NextDue: next, Timezone: e.location().String()})
	}
	return rows, nil
}
