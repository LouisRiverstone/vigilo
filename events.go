package vigilo

import (
	"context"
	"reflect"
	"sync"
	"time"
)

// Scheduler events (Illuminate\Console\Events\ScheduledTask*). Listen with vigilo.Listen[E].
type (
	// TaskStarting fires before a task's before hooks run.
	TaskStarting struct {
		Event *Event
		At    time.Time
	}
	// TaskFinished fires after a foreground task ends, whatever its outcome.
	TaskFinished struct {
		Event  *Event
		Result Result
	}
	// TaskBackgroundFinished fires when a RunInBackground task ends.
	TaskBackgroundFinished struct {
		Event  *Event
		Result Result
	}
	// TaskSkipped fires when a due task did not run: filters, environment, maintenance, pause,
	// overlap or another server.
	TaskSkipped struct {
		Event  *Event
		Reason string
		At     time.Time
	}
	// TaskFailed fires when a task returns an error or panics.
	TaskFailed struct {
		Event  *Event
		Result Result
		Err    error
	}
)

type listener struct {
	id uint64
	fn func(ctx context.Context, e any)
}

type eventBus struct {
	mu   sync.RWMutex
	next uint64
	subs map[reflect.Type][]listener
}

func (b *eventBus) add(t reflect.Type, fn func(ctx context.Context, e any)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[reflect.Type][]listener{}
	}
	b.next++
	id := b.next
	b.subs[t] = append(b.subs[t], listener{id: id, fn: fn})
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		ls := b.subs[t]
		for i, l := range ls {
			if l.id == id {
				b.subs[t] = append(ls[:i:i], ls[i+1:]...)
				return
			}
		}
	}
}

func (b *eventBus) fire(ctx context.Context, e any, onPanic func(any)) {
	b.mu.RLock()
	ls := append([]listener(nil), b.subs[reflect.TypeOf(e)]...)
	b.mu.RUnlock()
	for _, l := range ls {
		func() {
			defer func() {
				if r := recover(); r != nil {
					onPanic(r)
				}
			}()
			l.fn(ctx, e)
		}()
	}
}

// Listen subscribes fn to events of type E (TaskStarting, TaskFinished, ...) and returns the
// function that unsubscribes it. A panicking listener is logged and never stops the scheduler.
func Listen[E any](s *Schedule, fn func(ctx context.Context, e E)) (unsubscribe func()) {
	return s.events.add(reflect.TypeFor[E](), func(ctx context.Context, e any) { fn(ctx, e.(E)) })
}
