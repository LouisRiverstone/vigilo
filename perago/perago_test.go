package perago_test

import (
	"context"
	"errors"
	"testing"
	"time"

	peragolib "github.com/LouisRiverstone/perago"
	"github.com/LouisRiverstone/vigilo"
	vigiloperago "github.com/LouisRiverstone/vigilo/perago"
)

var ctx = context.Background()

type Prune struct{ Days int }

func (*Prune) Handle(context.Context) error { return nil }

func init() { peragolib.Register(&Prune{}) }

func newManager(t *testing.T) (*peragolib.Manager, *peragolib.MemoryDriver) {
	t.Helper()
	q := peragolib.NewMemoryDriver(0)
	m, err := peragolib.New(peragolib.Config{Default: "mem", Connections: map[string]peragolib.Connection{"mem": {Driver: q}}})
	if err != nil {
		t.Fatal(err)
	}
	return m, q
}

func TestScheduledJobIsQueuedOnPerago(t *testing.T) {
	m, q := newManager(t)
	now := time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)
	s, err := vigilo.New(vigiloperago.Wire(m, vigilo.Config{Now: func() time.Time { return now }}))
	if err != nil {
		t.Fatal(err)
	}
	s.Job(&Prune{Days: 30}, "maintenance", "").Daily()

	res, err := s.Run(ctx)
	if err != nil || len(res) != 1 || res[0].Status != vigilo.StatusRan {
		t.Fatalf("%+v %v", res, err)
	}
	if n, _ := q.Size(ctx, "maintenance"); n != 1 {
		t.Fatalf("maintenance queue holds %d jobs", n)
	}
	if res[0].Name != "*perago_test.Prune" {
		t.Fatalf("name %q", res[0].Name)
	}
}

func TestSharesPeragoCacheForLocks(t *testing.T) {
	m, _ := newManager(t)
	cfg := vigiloperago.Wire(m, vigilo.Config{})
	if cfg.Cache != vigilo.Cache(m.Cache()) {
		t.Fatal("Wire should hand perago's cache to the scheduler")
	}
	own := vigilo.NewMemoryCache()
	if got := vigiloperago.Wire(m, vigilo.Config{Cache: own}); got.Cache != vigilo.Cache(own) {
		t.Fatal("Wire must keep a Cache the caller set")
	}
}

func TestRejectsAJobThatIsNotAPeragoJob(t *testing.T) {
	m, _ := newManager(t)
	err := vigiloperago.Dispatcher{Manager: m}.Dispatch(ctx, "not a job", "", "")
	if vigilo.CodeOf(err) != vigilo.JobDispatchFailed {
		t.Fatalf("%v", err)
	}
	if !errors.Is(err, &vigilo.Error{Code: vigilo.JobDispatchFailed}) {
		t.Fatal("errors.Is by code")
	}
}

func TestWireCarriesPeragoMaintenance(t *testing.T) {
	down := false
	m, err := peragolib.New(peragolib.Config{Maintenance: func() bool { return down }})
	if err != nil {
		t.Fatal(err)
	}
	cfg := vigiloperago.Wire(m, vigilo.Config{})
	if cfg.Maintenance() {
		t.Fatal("up")
	}
	down = true
	if !cfg.Maintenance() {
		t.Fatal("perago down must pause the schedule")
	}
}

func TestPruneFailedDeletesOldFailures(t *testing.T) {
	now := time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)
	store := peragolib.NewMemoryFailedJobStore()
	_ = store.Log(ctx, peragolib.FailedJob{ID: "old", FailedAt: now.Add(-72 * time.Hour)})
	_ = store.Log(ctx, peragolib.FailedJob{ID: "new", FailedAt: now.Add(-time.Hour)})
	m, _ := peragolib.New(peragolib.Config{Failed: store, Now: func() time.Time { return now }})
	s, _ := vigilo.New(vigiloperago.Wire(m, vigilo.Config{}))
	vigiloperago.PruneFailed(s, m, 48*time.Hour).Daily()
	if res, err := s.Test(ctx, "perago:prune-failed"); err != nil || res.Err != nil {
		t.Fatalf("%v %v", err, res.Err)
	}
	if all, _ := store.All(ctx); len(all) != 1 || all[0].ID != "new" {
		t.Fatalf("%+v", all)
	}
}

func TestPruneBatchesNeedsABatchStore(t *testing.T) {
	m, _ := newManager(t)
	s, _ := vigilo.New(vigiloperago.Wire(m, vigilo.Config{}))
	vigiloperago.PruneBatches(s, m, time.Hour, 0, 0).Daily()
	res, err := s.Test(ctx, "perago:prune-batches")
	if err != nil || vigilo.CodeOf(res.Err) != vigilo.InvalidConfig {
		t.Fatalf("%v %v", err, res.Err)
	}
}

func TestMonitorQueuesRuns(t *testing.T) {
	m, _ := newManager(t)
	s, _ := vigilo.New(vigiloperago.Wire(m, vigilo.Config{}))
	e := vigiloperago.MonitorQueues(s, m, 10, "mem:default").EveryMinute()
	if res, err := s.Test(ctx, e.Name()); err != nil || res.Err != nil {
		t.Fatalf("%v %v", err, res.Err)
	}
}
