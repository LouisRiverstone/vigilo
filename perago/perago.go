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
// Logger and Now. Fields cfg already sets win, so a dedicated Cache stays.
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
	return cfg
}
