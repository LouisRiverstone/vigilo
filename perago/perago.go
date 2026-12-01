// Package perago connects vigilo to perago (github.com/LouisRiverstone/perago). vigilo itself
// never needs perago; this module is for applications that already queue jobs with it:
//
//	import vigiloperago "github.com/LouisRiverstone/vigilo/perago"
//
//	s, _ := vigilo.New(vigiloperago.Wire(m, vigilo.Config{}))
//	s.Job(&PruneSessions{}, "maintenance", "").Daily()
//
// Wire hands the scheduler perago's cache (so OnOneServer and WithoutOverlapping lock across
// every server perago's cache reaches: the database, Redis), its logger and its clock, and lets
// Schedule.Job dispatch perago jobs.
package perago

import (
	"context"
	"fmt"
	"time"

	peragolib "github.com/LouisRiverstone/perago"
	"github.com/LouisRiverstone/vigilo"
)

// Dispatcher queues Schedule.Job tasks on a perago manager.
type Dispatcher struct{ Manager *peragolib.Manager }

// Dispatch sends job, which must be a perago.Job, to queue on connection ("" keeps the defaults).
func (d Dispatcher) Dispatch(ctx context.Context, job any, queue, connection string) error {
	j, ok := job.(peragolib.Job)
	if !ok {
		return vigilo.Newf(vigilo.JobDispatchFailed, "%T is not a perago.Job", job)
	}
	p := d.Manager.Dispatch(j)
	if queue != "" {
		p = p.OnQueue(queue)
	}
	if connection != "" {
		p = p.OnConnection(connection)
	}
	_, err := p.Send(ctx)
	return err
}

// Wire fills the fields of cfg that perago provides and the caller left empty: Cache, Dispatcher,
// Logger, Now and Maintenance (perago's Config.Maintenance). Fields cfg already sets win, so a dedicated Cache stays.
func Wire(m *peragolib.Manager, cfg vigilo.Config) vigilo.Config {
	if cfg.Cache == nil {
		cfg.Cache = m.Cache()
	}
	if cfg.Dispatcher == nil {
		cfg.Dispatcher = Dispatcher{Manager: m}
	}
	if cfg.Logger == nil {
		cfg.Logger = m.Logger()
	}
	if cfg.Now == nil {
		cfg.Now = m.Now
	}
	if cfg.Maintenance == nil {
		cfg.Maintenance = m.InMaintenance
	}
	return cfg
}

// PruneFailed schedules queue:prune-failed: it deletes the failed jobs older than olderThan. Chain
// the frequency on the result: PruneFailed(s, m, 48*time.Hour).Daily().
func PruneFailed(s *vigilo.Schedule, m *peragolib.Manager, olderThan time.Duration) *vigilo.Event {
	return s.Call(func(ctx context.Context) error {
		_, err := m.FailedJobs().Prune(ctx, m.Now().Add(-olderThan))
		return err
	}).Named("perago:prune-failed")
}

// PruneBatches schedules queue:prune-batches: it deletes the finished batches older than
// olderThan, and the unfinished and cancelled ones too when their age is positive.
func PruneBatches(s *vigilo.Schedule, m *peragolib.Manager, olderThan, unfinished, cancelled time.Duration) *vigilo.Event {
	return s.Call(func(ctx context.Context) error {
		store := m.BatchStore()
		if store == nil {
			return vigilo.Newf(vigilo.InvalidConfig, "job batching needs perago Config.Batches")
		}
		steps := []struct {
			age time.Duration
			fn  func(context.Context, time.Time) (int64, error)
		}{{olderThan, store.Prune}, {unfinished, store.PruneUnfinished}, {cancelled, store.PruneCancelled}}
		for _, st := range steps {
			if st.age <= 0 {
				continue
			}
			if _, err := st.fn(ctx, m.Now().Add(-st.age)); err != nil {
				return err
			}
		}
		return nil
	}).Named("perago:prune-batches")
}

// MonitorQueues schedules queue:monitor: it checks each target ("connection:queue") and fires
// perago's QueueBusy event for those holding max jobs or more.
func MonitorQueues(s *vigilo.Schedule, m *peragolib.Manager, max int64, targets ...string) *vigilo.Event {
	return s.Call(func(ctx context.Context) error {
		_, err := m.Monitor(ctx, targets, max)
		return err
	}).Named(fmt.Sprintf("perago:monitor %v", targets))
}
