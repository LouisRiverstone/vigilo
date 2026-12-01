package vigilo_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LouisRiverstone/vigilo"
)

var ctx = context.Background()

// fakeClock is a manual clock: Sleep advances it instead of waiting.
type fakeClock struct {
	mu     sync.Mutex
	t      time.Time
	sleeps int
	after  func(n int) // called after the n-th Sleep
}

func newClock(t time.Time) *fakeClock { return &fakeClock{t: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.sleeps++
	n, after := c.sleeps, c.after
	c.mu.Unlock()
	if after != nil {
		after(n)
	}
	return nil
}

func at(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, time.UTC)
}

func newSchedule(t *testing.T, now time.Time, mod ...func(*vigilo.Config)) (*vigilo.Schedule, *fakeClock) {
	t.Helper()
	clk := newClock(now)
	cfg := vigilo.Config{Now: clk.Now, Sleep: clk.Sleep, Env: "testing"}
	for _, m := range mod {
		m(&cfg)
	}
	s, err := vigilo.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s, clk
}

func run(t *testing.T, s *vigilo.Schedule) []vigilo.Result {
	t.Helper()
	res, err := s.Run(ctx)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

func noop(context.Context) error { return nil }

func TestExpressions(t *testing.T) {
	cases := []struct {
		name string
		set  func(e *vigilo.Event) *vigilo.Event
		want string
	}{
		{"default", func(e *vigilo.Event) *vigilo.Event { return e }, "* * * * *"},
		{"everyTwoMinutes", (*vigilo.Event).EveryTwoMinutes, "*/2 * * * *"},
		{"everyThirtyMinutes", (*vigilo.Event).EveryThirtyMinutes, "0,30 * * * *"},
		{"hourly", (*vigilo.Event).Hourly, "0 * * * *"},
		{"hourlyAt", func(e *vigilo.Event) *vigilo.Event { return e.HourlyAt(17) }, "17 * * * *"},
		{"hourlyAt many", func(e *vigilo.Event) *vigilo.Event { return e.HourlyAt(5, 35) }, "5,35 * * * *"},
		{"everyOddHour", func(e *vigilo.Event) *vigilo.Event { return e.EveryOddHour() }, "0 1-23/2 * * *"},
		{"everyTwoHours at 10", func(e *vigilo.Event) *vigilo.Event { return e.EveryTwoHours(10) }, "10 */2 * * *"},
		{"everySixHours", func(e *vigilo.Event) *vigilo.Event { return e.EverySixHours() }, "0 */6 * * *"},
		{"daily", (*vigilo.Event).Daily, "0 0 * * *"},
		{"dailyAt", func(e *vigilo.Event) *vigilo.Event { return e.DailyAt("13:05") }, "5 13 * * *"},
		{"twiceDaily", func(e *vigilo.Event) *vigilo.Event { return e.TwiceDaily(1, 13) }, "0 1,13 * * *"},
		{"twiceDailyAt", func(e *vigilo.Event) *vigilo.Event { return e.TwiceDailyAt(1, 13, 15) }, "15 1,13 * * *"},
		{"daysOfMonth", func(e *vigilo.Event) *vigilo.Event { return e.DaysOfMonth(1, 10, 20) }, "* * 1,10,20 * *"},
		{"weekdays", (*vigilo.Event).Weekdays, "* * * * 1-5"},
		{"weekends", (*vigilo.Event).Weekends, "* * * * 0,6"},
		{"weekdays then at", func(e *vigilo.Event) *vigilo.Event { return e.Weekdays().At("8:00") }, "0 8 * * 1-5"},
		{"days", func(e *vigilo.Event) *vigilo.Event { return e.Days(time.Sunday, time.Wednesday) }, "* * * * 0,3"},
		{"mondays", (*vigilo.Event).Mondays, "* * * * 1"},
		{"weekly", (*vigilo.Event).Weekly, "0 0 * * 0"},
		{"weeklyOn", func(e *vigilo.Event) *vigilo.Event { return e.WeeklyOn(time.Monday, "8:00") }, "0 8 * * 1"},
		{"monthly", (*vigilo.Event).Monthly, "0 0 1 * *"},
		{"monthlyOn", func(e *vigilo.Event) *vigilo.Event { return e.MonthlyOn(4, "15:00") }, "0 15 4 * *"},
		{"twiceMonthly", func(e *vigilo.Event) *vigilo.Event { return e.TwiceMonthly(1, 16, "13:00") }, "0 13 1,16 * *"},
		{"quarterly", (*vigilo.Event).Quarterly, "0 0 1 1-12/3 *"},
		{"quarterlyOn", func(e *vigilo.Event) *vigilo.Event { return e.QuarterlyOn(4, "14:00") }, "0 14 4 1-12/3 *"},
		{"yearly", (*vigilo.Event).Yearly, "0 0 1 1 *"},
		{"yearlyOn", func(e *vigilo.Event) *vigilo.Event { return e.YearlyOn(time.June, 1, "17:00") }, "0 17 1 6 *"},
		{"cron", func(e *vigilo.Event) *vigilo.Event { return e.Cron("*/5 8-17 * * 1-5") }, "*/5 8-17 * * 1-5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newSchedule(t, at(2026, 1, 1, 0, 0))
			e := tc.set(s.Call(noop))
			if got := e.Expression(); got != tc.want {
				t.Fatalf("expression %q, want %q", got, tc.want)
			}
			if err := s.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
		})
	}
}

func TestInvalidArgumentsSurfaceAsErrors(t *testing.T) {
	cases := map[string]struct {
		set  func(e *vigilo.Event) *vigilo.Event
		code vigilo.Code
	}{
		"bad cron":      {func(e *vigilo.Event) *vigilo.Event { return e.Cron("* * *") }, vigilo.InvalidCron},
		"bad range":     {func(e *vigilo.Event) *vigilo.Event { return e.Cron("61 * * * *") }, vigilo.InvalidCron},
		"bad time":      {func(e *vigilo.Event) *vigilo.Event { return e.DailyAt("25:00") }, vigilo.InvalidTime},
		"bad minute":    {func(e *vigilo.Event) *vigilo.Event { return e.HourlyAt(60) }, vigilo.InvalidTime},
		"bad day":       {func(e *vigilo.Event) *vigilo.Event { return e.DaysOfMonth(32) }, vigilo.InvalidTime},
		"bad window":    {func(e *vigilo.Event) *vigilo.Event { return e.Between("7am", "5pm") }, vigilo.InvalidTime},
		"bad timezone":  {func(e *vigilo.Event) *vigilo.Event { return e.Timezone("Mars/Base") }, vigilo.InvalidTimezone},
		"background on": {func(e *vigilo.Event) *vigilo.Event { return e.RunInBackground() }, vigilo.BackgroundUnsupported},
		"output on":     {func(e *vigilo.Event) *vigilo.Event { return e.SendOutputTo("x") }, vigilo.OutputUnsupported},
		"unnamed lock":  {func(e *vigilo.Event) *vigilo.Event { return e.WithoutOverlapping() }, vigilo.UnnamedTask},
		"unnamed one":   {func(e *vigilo.Event) *vigilo.Event { return e.OnOneServer() }, vigilo.UnnamedTask},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, _ := newSchedule(t, at(2026, 1, 1, 0, 0))
			tc.set(s.Call(noop))
			err := s.Validate()
			if vigilo.CodeOf(err) != tc.code {
				t.Fatalf("code %q (%v), want %q", vigilo.CodeOf(err), err, tc.code)
			}
			if _, err := s.Run(ctx); vigilo.CodeOf(err) != tc.code {
				t.Fatalf("Run did not refuse: %v", err)
			}
		})
	}
}

func TestInvalidConfigurations(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 1, 1, 0, 0))
	s.Exec("true").EmailOutputTo("a@b.c")
	if !errors.Is(s.Validate(), vigilo.ErrInvalidConfig) {
		t.Fatalf("a Mailer is required: %v", s.Validate())
	}

	s, _ = newSchedule(t, at(2026, 1, 1, 0, 0))
	s.Call(noop).Named("x").OnOneServer()
	s.Call(noop).Named("x").WithoutOverlapping()
	if !errors.Is(s.Validate(), vigilo.ErrInvalidConfig) {
		t.Fatalf("locked tasks need unique names: %v", s.Validate())
	}
}

func TestIsDue(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 1, 1, 0, 0))
	due := func(e *vigilo.Event, when time.Time) bool {
		t.Helper()
		ok, err := e.IsDue(when)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	d := s.Call(noop).DailyAt("13:00")
	if !due(d, at(2026, 3, 3, 13, 0)) || due(d, at(2026, 3, 3, 13, 1)) || due(d, at(2026, 3, 3, 12, 59)) {
		t.Fatal("DailyAt matches its minute only")
	}
	if !due(d, time.Date(2026, 3, 3, 13, 0, 59, 0, time.UTC)) {
		t.Fatal("seconds inside the minute still match")
	}
	w := s.Call(noop).Weekdays().At("08:00")
	if !due(w, at(2026, 11, 30, 8, 0)) || due(w, at(2026, 11, 29, 8, 0)) { // Monday vs Sunday
		t.Fatal("Weekdays skips the weekend")
	}
	tz := s.Call(noop).DailyAt("09:00").Timezone("America/New_York")
	if !due(tz, at(2026, 1, 15, 14, 0)) || due(tz, at(2026, 1, 15, 9, 0)) { // UTC-5 in January
		t.Fatal("Timezone moves the minute")
	}
	next, err := d.NextRun(at(2026, 3, 3, 13, 0))
	if err != nil || !next.Equal(at(2026, 3, 4, 13, 0)) {
		t.Fatalf("NextRun = %v, %v", next, err)
	}
}

func TestRunOnlyRunsDueTasksInOrder(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	var order []string
	mark := func(n string) func(context.Context) error {
		return func(context.Context) error { order = append(order, n); return nil }
	}
	s.Call(mark("a")).Named("a").EveryMinute()
	s.Call(mark("b")).Named("b").DailyAt("14:00")
	s.Call(mark("c")).Named("c").DailyAt("13:00")

	res := run(t, s)
	if strings.Join(order, ",") != "a,c" || len(res) != 2 {
		t.Fatalf("ran %v, results %d", order, len(res))
	}
	if res[0].Status != vigilo.StatusRan || res[0].Name != "a" || res[1].Name != "c" {
		t.Fatalf("results %+v", res)
	}
}

func TestSkipConstraints(t *testing.T) {
	maintenance := false
	s, clk := newSchedule(t, at(2026, 3, 3, 12, 0), func(c *vigilo.Config) { c.Maintenance = func() bool { return maintenance } })
	ran := map[string]bool{}
	task := func(n string) func(context.Context) error {
		return func(context.Context) error { ran[n] = true; return nil }
	}
	s.Call(task("plain")).Named("plain")
	s.Call(task("when-false")).Named("when-false").When(func() bool { return false })
	s.Call(task("when-true")).Named("when-true").When(func() bool { return true })
	s.Call(task("skip-true")).Named("skip-true").Skip(func() bool { return true })
	s.Call(task("env-other")).Named("env-other").Environments("production")
	s.Call(task("env-this")).Named("env-this").Environments("production", "testing")
	s.Call(task("between-in")).Named("between-in").Between("11:00", "13:00")
	s.Call(task("between-out")).Named("between-out").Between("13:00", "14:00")
	s.Call(task("unless-in")).Named("unless-in").UnlessBetween("11:00", "13:00")
	s.Call(task("overnight-in")).Named("overnight-in").Between("22:00", "06:00")
	s.Call(task("maint")).Named("maint").EvenInMaintenanceMode()
	s.Call(task("paused")).Named("paused").EvenWhenPaused()

	res := run(t, s)
	for _, n := range []string{"plain", "when-true", "env-this", "between-in", "maint", "paused"} {
		if !ran[n] {
			t.Errorf("%s should run", n)
		}
	}
	for _, n := range []string{"when-false", "skip-true", "env-other", "between-out", "unless-in", "overnight-in"} {
		if ran[n] {
			t.Errorf("%s should not run", n)
		}
	}
	reasons := map[string]string{}
	for _, r := range res {
		if r.Status == vigilo.StatusSkipped {
			reasons[r.Name] = r.Reason
		}
	}
	if reasons["env-other"] != vigilo.ReasonEnvironment || reasons["when-false"] != vigilo.ReasonFilters {
		t.Fatalf("reasons %v", reasons)
	}

	clear(ran)
	maintenance = true
	run(t, s)
	if ran["plain"] || !ran["maint"] {
		t.Fatalf("maintenance skips all but EvenInMaintenanceMode: %v", ran)
	}

	clear(ran)
	maintenance = false
	if err := s.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Paused(ctx) {
		t.Fatal("not paused")
	}
	run(t, s)
	if ran["plain"] || !ran["paused"] {
		t.Fatalf("pause skips all but EvenWhenPaused: %v", ran)
	}
	_ = s.Resume(ctx)
	clear(ran)
	run(t, s)
	if !ran["plain"] {
		t.Fatal("Resume did not resume")
	}
	_ = clk
}

func TestLastDayOfMonth(t *testing.T) {
	s, clk := newSchedule(t, at(2026, 2, 27, 15, 0))
	n := 0
	s.Call(func(context.Context) error { n++; return nil }).Named("eom").LastDayOfMonth("15:00")
	run(t, s)
	clk.t = at(2026, 2, 28, 15, 0)
	run(t, s)
	clk.t = at(2026, 3, 30, 15, 0)
	run(t, s)
	clk.t = at(2026, 3, 31, 15, 0)
	run(t, s)
	if n != 2 {
		t.Fatalf("ran %d times, want Feb 28 and Mar 31", n)
	}
}

func TestWithoutOverlapping(t *testing.T) {
	cache := vigilo.NewMemoryCache()
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Cache = cache })
	var inner []vigilo.Result
	runs := 0
	s.Call(func(context.Context) error {
		runs++
		inner = run(t, s) // the same task is due again while it runs
		return nil
	}).Named("slow").WithoutOverlapping()

	run(t, s)
	if runs != 1 || len(inner) != 1 || inner[0].Status != vigilo.StatusSkipped || inner[0].Reason != vigilo.ReasonOverlapping {
		t.Fatalf("runs %d, inner %+v", runs, inner)
	}
	run(t, s)
	if runs != 2 {
		t.Fatal("the lock must be released after a run")
	}
}

func TestOverlapLockReleasedAfterFailureAndPanic(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	s.Call(func(context.Context) error { panic("boom") }).Named("p").WithoutOverlapping()
	s.Call(func(context.Context) error { return errors.New("nope") }).Named("f").WithoutOverlapping()
	for i := 0; i < 2; i++ {
		res := run(t, s)
		if len(res) != 2 || res[0].Status != vigilo.StatusFailed || res[1].Status != vigilo.StatusFailed {
			t.Fatalf("pass %d: %+v", i, res)
		}
		if !errors.Is(res[0].Err, vigilo.ErrRunPanicked) || !errors.Is(res[1].Err, vigilo.ErrRunFailed) {
			t.Fatalf("errors %v / %v", res[0].Err, res[1].Err)
		}
	}
}

func TestOverlapLockExpires(t *testing.T) {
	cache := vigilo.NewMemoryCache()
	now := at(2026, 3, 3, 13, 0)
	cache.SetClock(func() time.Time { return now })
	s, _ := newSchedule(t, now, func(c *vigilo.Config) { c.Cache = cache })
	runs := 0
	s.Call(func(context.Context) error { runs++; return nil }).Named("x").WithoutOverlapping(10 * time.Minute)

	// A crashed run left its lock behind.
	_, _ = cache.Add(ctx, "vigilo:overlap:x", "stale", 10*time.Minute)
	run(t, s)
	if runs != 0 {
		t.Fatal("a held lock skips the task")
	}
	now = now.Add(11 * time.Minute)
	run(t, s)
	if runs != 1 {
		t.Fatal("an expired lock no longer blocks")
	}

	_, _ = cache.Add(ctx, "vigilo:overlap:x", "stale", 0)
	n, err := s.ClearLocks(ctx)
	if err != nil || n != 1 {
		t.Fatalf("ClearLocks = %d, %v", n, err)
	}
	run(t, s)
	if runs != 2 {
		t.Fatal("ClearLocks did not free the lock")
	}
}

func TestOnOneServer(t *testing.T) {
	shared := vigilo.NewMemoryCache()
	var ran atomic.Int32
	build := func() *vigilo.Schedule {
		s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Cache = shared })
		s.Call(func(context.Context) error { ran.Add(1); return nil }).Named("report").OnOneServer()
		return s
	}
	a, b := build(), build()
	ra, rb := run(t, a), run(t, b)
	if ran.Load() != 1 {
		t.Fatalf("ran %d times across two servers", ran.Load())
	}
	skipped := ra[0]
	if skipped.Status == vigilo.StatusRan {
		skipped = rb[0]
	}
	if skipped.Status != vigilo.StatusSkipped || skipped.Reason != vigilo.ReasonOtherServer {
		t.Fatalf("loser: %+v", skipped)
	}
}

// Two services share one cache and both name a task "cleanup": a Namespace each keeps their
// locks apart, so both run; without one the second would be skipped as "another server".
func TestNamespaceKeepsServicesApart(t *testing.T) {
	shared := vigilo.NewMemoryCache()
	var ran atomic.Int32
	build := func(namespace string) *vigilo.Schedule {
		s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Cache = shared; c.Namespace = namespace })
		s.Call(func(context.Context) error { ran.Add(1); return nil }).Named("cleanup").OnOneServer().WithoutOverlapping()
		return s
	}
	run(t, build("billing"))
	run(t, build("search"))
	if ran.Load() != 2 {
		t.Fatalf("ran %d times, want one per service", ran.Load())
	}
	// Replicas of one service still elect a single runner.
	run(t, build("billing"))
	if ran.Load() != 2 {
		t.Fatalf("a replica of billing ran too: %d", ran.Load())
	}
}

func TestNamespaceScopesPause(t *testing.T) {
	shared := vigilo.NewMemoryCache()
	mk := func(namespace string) *vigilo.Schedule {
		s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Cache = shared; c.Namespace = namespace })
		return s
	}
	billing, search := mk("billing"), mk("search")
	if err := billing.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if !billing.Paused(ctx) || search.Paused(ctx) {
		t.Fatal("pause must stay inside its namespace")
	}
}

func TestAlwaysOnOneServer(t *testing.T) {
	shared := vigilo.NewMemoryCache()
	var named, unnamed atomic.Int32
	for i := 0; i < 2; i++ {
		s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Cache = shared })
		s.AlwaysOnOneServer()
		s.Call(func(context.Context) error { named.Add(1); return nil }).Named("n")
		s.Call(func(context.Context) error { unnamed.Add(1); return nil })
		run(t, s)
	}
	if named.Load() != 1 || unnamed.Load() != 2 {
		t.Fatalf("named ran %d (want 1), unnamed ran %d (want 2)", named.Load(), unnamed.Load())
	}
}

type failingCache struct{ vigilo.Cache }

func (failingCache) Add(context.Context, string, string, time.Duration) (bool, error) {
	return false, errors.New("cache down")
}

func TestCacheFailureFailsTheTaskInsteadOfRunningUnlocked(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Cache = failingCache{vigilo.NewMemoryCache()} })
	ran := false
	s.Call(func(context.Context) error { ran = true; return nil }).Named("x").WithoutOverlapping()
	res := run(t, s)
	if ran || res[0].Status != vigilo.StatusFailed || !errors.Is(res[0].Err, vigilo.ErrCacheFailed) {
		t.Fatalf("ran=%v result=%+v", ran, res[0])
	}
}

func TestGroup(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 0, 0))
	s.Group(func(e *vigilo.Event) { e.Daily().OnOneServer() }, func(s *vigilo.Schedule) {
		s.Call(noop).Named("a")
		s.Call(noop).Named("b").Hourly()
	})
	c := s.Call(noop)
	evs := s.Events()
	if evs[0].Expression() != "0 0 * * *" || evs[1].Expression() != "0 0 * * *" && evs[1].Expression() != "0 * * * *" || c.Expression() != "* * * * *" {
		t.Fatalf("group did not apply: %s | %s | %s", evs[0].Expression(), evs[1].Expression(), c.Expression())
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err) // both group tasks are named, the one after the group is not locked
	}
}

func TestHooksOrderAndOutcomes(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	var log []string
	push := func(v string) { log = append(log, v) }
	s.Call(func(context.Context) error { push("task"); return nil }).Named("ok").
		Before(func(context.Context) { push("before") }).
		OnFailure(func(context.Context, vigilo.Result) { push("onFailure") }).
		OnSuccess(func(context.Context, vigilo.Result) { push("onSuccess") }).
		After(func(context.Context, vigilo.Result) { push("after") })
	run(t, s)
	if got := strings.Join(log, ","); got != "before,task,onSuccess,after" {
		t.Fatalf("success order %s", got)
	}

	s, _ = newSchedule(t, at(2026, 3, 3, 13, 0))
	log = nil
	s.Call(func(context.Context) error { push("task"); return errors.New("x") }).Named("bad").
		OnSuccess(func(context.Context, vigilo.Result) { push("onSuccess") }).
		OnFailure(func(_ context.Context, r vigilo.Result) {
			push("onFailure")
			if r.Err == nil {
				t.Error("OnFailure gets the error")
			}
		}).
		After(func(context.Context, vigilo.Result) { push("after") })
	res := run(t, s)
	if got := strings.Join(log, ","); got != "task,onFailure,after" || res[0].Status != vigilo.StatusFailed {
		t.Fatalf("failure order %s, %+v", got, res[0])
	}
}

func TestPanickingHooksAndListenersDoNotStopTheScheduler(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	second := false
	s.Call(noop).Named("a").Before(func(context.Context) { panic("hook") }).After(func(context.Context, vigilo.Result) { panic("hook") })
	s.Call(func(context.Context) error { second = true; return nil }).Named("b")
	vigilo.Listen(s, func(context.Context, vigilo.TaskStarting) { panic("listener") })
	res := run(t, s)
	if !second || res[0].Status != vigilo.StatusRan {
		t.Fatalf("second=%v %+v", second, res)
	}
}

func TestEvents(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	var log []string
	vigilo.Listen(s, func(_ context.Context, e vigilo.TaskStarting) { log = append(log, "starting:"+e.Event.Name()) })
	vigilo.Listen(s, func(_ context.Context, e vigilo.TaskFinished) { log = append(log, "finished:"+e.Event.Name()) })
	vigilo.Listen(s, func(_ context.Context, e vigilo.TaskFailed) { log = append(log, "failed:"+e.Event.Name()) })
	vigilo.Listen(s, func(_ context.Context, e vigilo.TaskSkipped) {
		log = append(log, "skipped:"+e.Event.Name()+":"+e.Reason)
	})
	unsub := vigilo.Listen(s, func(context.Context, vigilo.TaskStarting) { log = append(log, "unsubscribed ran") })
	unsub()
	s.Call(noop).Named("ok")
	s.Call(func(context.Context) error { return errors.New("x") }).Named("bad")
	s.Call(noop).Named("skip").Skip(func() bool { return true })
	run(t, s)
	want := "starting:ok,finished:ok,starting:bad,failed:bad,finished:bad,skipped:skip:filters"
	if got := strings.Join(log, ","); got != want {
		t.Fatalf("events\n got %s\nwant %s", got, want)
	}
}

func TestSubMinuteTasks(t *testing.T) {
	s, clk := newSchedule(t, at(2026, 3, 3, 13, 0))
	var at []int
	s.Call(func(context.Context) error { at = append(at, clk.Now().Second()); return nil }).Named("ten").EveryTenSeconds()
	res := run(t, s)
	if len(res) != 6 || len(at) != 6 || at[0] != 0 || at[5] != 50 {
		t.Fatalf("ran at seconds %v", at)
	}
}

func TestInterruptStopsSubMinuteLoop(t *testing.T) {
	s, clk := newSchedule(t, at(2026, 3, 3, 13, 0))
	runs := 0
	s.Call(func(context.Context) error { runs++; return nil }).Named("five").EveryFiveSeconds()
	clk.after = func(n int) {
		if n == 2 {
			_ = s.Interrupt(ctx)
		}
	}
	run(t, s)
	if runs != 2 { // second 0, second 5; interrupted before second 10
		t.Fatalf("ran %d times", runs)
	}
	if !s.Interrupted(ctx) {
		t.Fatal("interrupt flag lost")
	}
	run(t, s) // a new Run clears a stale signal
	if s.Interrupted(ctx) {
		t.Fatal("Run should clear the interrupt signal")
	}
}

func TestExecOutputHooksAndFailures(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	dir := t.TempDir()
	sent, appended := filepath.Join(dir, "sent.log"), filepath.Join(dir, "appended.log")
	var failed []string
	s.Exec("sh", "-c", "echo hello").Named("hi").SendOutputTo(sent)
	s.Shell("echo one; exit 3").Named("exit3").AppendOutputTo(appended).OnFailure(func(_ context.Context, r vigilo.Result) { failed = append(failed, r.Output) })
	res := run(t, s)
	run(t, s)
	if res[0].Status != vigilo.StatusRan || res[0].Output != "hello\n" {
		t.Fatalf("exec result %+v", res[0])
	}
	if b, _ := os.ReadFile(sent); string(b) != "hello\n" {
		t.Fatalf("SendOutputTo wrote %q", b)
	}
	if res[1].Status != vigilo.StatusFailed || !errors.Is(res[1].Err, vigilo.ErrRunFailed) {
		t.Fatalf("nonzero exit must fail: %+v", res[1])
	}
	if b, _ := os.ReadFile(appended); string(b) != "one\none\n" {
		t.Fatalf("AppendOutputTo wrote %q", b)
	}
	if len(failed) != 2 || failed[0] != "one\n" {
		t.Fatalf("OnFailure outputs %q", failed)
	}
}

func TestOutputIsCappedInMemoryButNotInTheFile(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	file := filepath.Join(t.TempDir(), "big.log")
	s.Shell("head -c 2000000 /dev/zero | tr '\\0' x").Named("big").SendOutputTo(file)
	res := run(t, s)
	if res[0].Status != vigilo.StatusRan || !strings.HasSuffix(res[0].Output, "[output truncated]\n") || len(res[0].Output) > 1<<20+64 {
		t.Fatalf("status %s, output %d bytes (%v)", res[0].Status, len(res[0].Output), res[0].Err)
	}
	if fi, err := os.Stat(file); err != nil || fi.Size() != 2000000 || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", fi, err)
	}
}

func TestOutputFileErrorFailsWithoutRunning(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	s.Exec("true").Named("x").SendOutputTo(filepath.Join(t.TempDir(), "missing", "out.log"))
	res := run(t, s)
	if res[0].Status != vigilo.StatusFailed || vigilo.CodeOf(res[0].Err) != vigilo.OutputFailed {
		t.Fatalf("%+v", res[0])
	}
}

type fakeMailer struct{ sent []string }

func (m *fakeMailer) Send(_ context.Context, to []string, subject, body string) error {
	m.sent = append(m.sent, strings.Join(to, ",")+"|"+subject+"|"+body)
	return nil
}

func TestEmailOutput(t *testing.T) {
	mail := &fakeMailer{}
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Mailer = mail })
	s.Shell("echo ok").Named("always").EmailOutputTo("a@x.io", "b@x.io")
	s.Shell("echo fine").Named("quiet").EmailOutputOnFailure("a@x.io")
	s.Shell("echo bad; exit 1").Named("loud").EmailOutputOnFailure("a@x.io")
	run(t, s)
	want := []string{
		"a@x.io,b@x.io|Scheduled Job Output For [always]|ok\n",
		"a@x.io|Scheduled Job Output For [loud]|bad\n",
	}
	if strings.Join(mail.sent, "#") != strings.Join(want, "#") {
		t.Fatalf("sent %q", mail.sent)
	}
}

func TestBackgroundTasksRunConcurrently(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	var finished atomic.Int32
	vigilo.Listen(s, func(context.Context, vigilo.TaskBackgroundFinished) { finished.Add(1) })
	start := time.Now()
	s.Shell("sleep 0.3").Named("a").RunInBackground()
	s.Shell("sleep 0.3").Named("b").RunInBackground()
	res := run(t, s)
	if d := time.Since(start); d > 550*time.Millisecond {
		t.Fatalf("background tasks ran one after another (%v)", d)
	}
	if len(res) != 2 || finished.Load() != 2 {
		t.Fatalf("results %d, background events %d", len(res), finished.Load())
	}
}

func TestPings(t *testing.T) {
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.URL.Path)
		mu.Unlock()
	}))
	defer srv.Close()
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	s.Call(noop).Named("ok").PingBefore(srv.URL+"/before").ThenPing(srv.URL+"/then").
		PingOnSuccess(srv.URL+"/success").PingOnFailure(srv.URL+"/failure").
		ThenPingIf(false, srv.URL+"/never").PingOnSuccessIf(true, srv.URL+"/success-if")
	s.Call(func(context.Context) error { return errors.New("x") }).Named("bad").PingOnFailure(srv.URL + "/failure-bad")
	s.Call(noop).Named("dead").ThenPing("http://127.0.0.1:1/unreachable") // a failed ping never fails the task
	res := run(t, s)
	if got := strings.Join(hits, ","); got != "/before,/then,/success,/success-if,/failure-bad" {
		t.Fatalf("pings %s", got)
	}
	if res[2].Status != vigilo.StatusRan {
		t.Fatalf("ping failure failed the task: %+v", res[2])
	}
}

type fakeDispatcher struct{ got []string }

func (d *fakeDispatcher) Dispatch(_ context.Context, job any, queue, conn string) error {
	d.got = append(d.got, strings.Join([]string{job.(string), queue, conn}, "/"))
	return nil
}

func TestJob(t *testing.T) {
	d := &fakeDispatcher{}
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Dispatcher = d })
	s.Job("prune", "low", "redis")
	run(t, s)
	if len(d.got) != 1 || d.got[0] != "prune/low/redis" {
		t.Fatalf("dispatched %v", d.got)
	}

	s, _ = newSchedule(t, at(2026, 3, 3, 13, 0))
	s.Job("prune", "", "")
	res := run(t, s)
	if res[0].Status != vigilo.StatusFailed || !errors.Is(res[0].Err, vigilo.ErrRunFailed) && vigilo.CodeOf(res[0].Err) != vigilo.InvalidConfig {
		t.Fatalf("a Job without a Dispatcher must fail clearly: %+v", res[0])
	}
}

type recordingRunner struct{ calls []string }

func (r *recordingRunner) RunCommand(_ context.Context, name string, args []string, out io.Writer) error {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	_, _ = out.Write([]byte("done"))
	return nil
}

func TestCommandInProcessAndAsSubprocess(t *testing.T) {
	rr := &recordingRunner{}
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.CommandRunner = rr })
	s.Command("emails:send", "--force")
	res := run(t, s)
	if len(rr.calls) != 1 || rr.calls[0] != "emails:send --force" || res[0].Output != "done" || res[0].Name != "emails:send --force" {
		t.Fatalf("calls %v, result %+v", rr.calls, res[0])
	}

	// Without a runner the command is the executable called with the command name.
	s, _ = newSchedule(t, at(2026, 3, 3, 13, 0), func(c *vigilo.Config) { c.Executable = "echo" })
	s.Command("emails:send", "--force")
	if res = run(t, s); res[0].Output != "emails:send --force\n" {
		t.Fatalf("subprocess output %q (%v)", res[0].Output, res[0].Err)
	}
}

func TestTestRunsIgnoringSchedule(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 0))
	n := 0
	s.Call(func(context.Context) error { n++; return nil }).Named("later").DailyAt("23:00").Skip(func() bool { return true })
	r, err := s.Test(ctx, "later")
	if err != nil || r.Status != vigilo.StatusRan || n != 1 {
		t.Fatalf("%+v %v n=%d", r, err, n)
	}
	if _, err := s.Test(ctx, "missing"); !errors.Is(err, vigilo.ErrTaskNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestList(t *testing.T) {
	s, _ := newSchedule(t, at(2026, 3, 3, 13, 30))
	s.Call(noop).Named("daily").DailyAt("14:00")
	s.Call(noop).Named("fast").EveryTenSeconds()
	rows, err := s.List()
	if err != nil || len(rows) != 2 {
		t.Fatalf("%v %v", rows, err)
	}
	if !rows[0].NextDue.Equal(at(2026, 3, 3, 14, 0)) || rows[0].Expression != "0 14 * * *" || rows[1].RepeatEvery != 10 || rows[0].Timezone != "UTC" {
		t.Fatalf("%+v", rows)
	}
}

func TestWorkRunsEveryMinuteUntilCanceled(t *testing.T) {
	s, clk := newSchedule(t, time.Date(2026, 3, 3, 13, 0, 30, 0, time.UTC))
	cctx, cancel := context.WithCancel(ctx)
	var mu sync.Mutex
	var minutes []int
	vigilo.Listen(s, func(_ context.Context, e vigilo.TaskStarting) {
		mu.Lock()
		defer mu.Unlock()
		minutes = append(minutes, e.At.Minute())
		if len(minutes) == 3 {
			cancel()
		}
	})
	s.Call(noop).Named("tick")
	clk.after = func(int) { time.Sleep(time.Millisecond) } // let each tick's goroutine start
	if err := s.Work(cctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(minutes) < 3 || minutes[0] != 1 || minutes[1] != 2 || minutes[2] != 3 {
		t.Fatalf("ticks at minutes %v", minutes)
	}
}

func TestMemoryCache(t *testing.T) {
	c := vigilo.NewMemoryCache()
	now := at(2026, 1, 1, 0, 0)
	c.SetClock(func() time.Time { return now })
	if ok, _ := c.Add(ctx, "k", "a", time.Minute); !ok {
		t.Fatal("first Add wins")
	}
	if ok, _ := c.Add(ctx, "k", "b", time.Minute); ok {
		t.Fatal("second Add loses")
	}
	if ok, _ := c.ForgetIf(ctx, "k", "b"); ok {
		t.Fatal("ForgetIf only for the owner")
	}
	now = now.Add(time.Minute)
	if _, ok, _ := c.Get(ctx, "k"); ok {
		t.Fatal("expired")
	}
	_ = c.Put(ctx, "k", "z", 0)
	if v, ok, _ := c.Get(ctx, "k"); !ok || v != "z" {
		t.Fatal("ttl 0 never expires")
	}
	if ok, _ := c.ForgetIf(ctx, "k", "z"); !ok {
		t.Fatal("owner releases")
	}
}
