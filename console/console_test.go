package console_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LouisRiverstone/vigilo"
	"github.com/LouisRiverstone/vigilo/console"
)

var ctx = context.Background()

type fixture struct {
	app      *console.App
	s        *vigilo.Schedule
	out, err *bytes.Buffer
	ran      int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	s, err := vigilo.New(vigilo.Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{s: s, out: &bytes.Buffer{}, err: &bytes.Buffer{}}
	s.Call(func(context.Context) error { f.ran++; return nil }).Named("ok").EveryMinute().WithoutOverlapping()
	s.Call(func(context.Context) error { return errors.New("boom") }).Named("bad").DailyAt("10:00")
	s.Call(func(context.Context) error { return nil }).Named("later").DailyAt("23:00")
	f.app = &console.App{Schedule: func(context.Context) (*vigilo.Schedule, error) { return s, nil }, Out: f.out, Err: f.err}
	return f
}

func (f *fixture) run(t *testing.T, want int, args ...string) string {
	t.Helper()
	f.out.Reset()
	f.err.Reset()
	if got := f.app.Run(ctx, args); got != want {
		t.Fatalf("%v: exit %d, want %d\nout: %s\nerr: %s", args, got, want, f.out, f.err)
	}
	return f.out.String()
}

func TestRunReportsAndExitsNonZeroOnFailure(t *testing.T) {
	f := newFixture(t)
	out := f.run(t, console.ExitError, "schedule:run")
	if !strings.Contains(out, "ok  DONE") || !strings.Contains(out, "bad  FAIL") || f.ran != 1 {
		t.Fatalf("output:\n%s", out)
	}
}

func TestListShowsNextDue(t *testing.T) {
	f := newFixture(t)
	out := f.run(t, console.ExitOK, "schedule:list")
	for _, want := range []string{"* * * * *", "0 23 * * *", "later", "Next due: 2026-11-20 23:00 UTC"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestTest(t *testing.T) {
	f := newFixture(t)
	f.run(t, console.ExitOK, "schedule:test", "later")
	f.run(t, console.ExitError, "schedule:test", "missing")
	f.run(t, console.ExitError, "schedule:test", "bad")
	f.run(t, console.ExitUsage, "schedule:test")
}

func TestPauseContinueInterruptClearCache(t *testing.T) {
	f := newFixture(t)
	f.run(t, console.ExitOK, "schedule:pause")
	if out := f.run(t, console.ExitOK, "schedule:run"); !strings.Contains(out, "SKIPPED (paused)") || f.ran != 0 {
		t.Fatalf("paused run:\n%s", out)
	}
	f.run(t, console.ExitOK, "schedule:continue")
	f.run(t, console.ExitError, "schedule:run")
	if f.ran != 1 {
		t.Fatal("continue did not resume")
	}
	if !strings.Contains(f.run(t, console.ExitOK, "schedule:interrupt"), "interrupt") || !f.s.Interrupted(ctx) {
		t.Fatal("interrupt")
	}
	_, _ = f.s.Cache().Add(ctx, "vigilo:overlap:ok", "stale", 0)
	if out := f.run(t, console.ExitOK, "schedule:clear-cache"); !strings.Contains(out, "Cleared 1") {
		t.Fatalf("clear-cache:\n%s", out)
	}
}

func TestUsageAndErrors(t *testing.T) {
	f := newFixture(t)
	if out := f.run(t, console.ExitOK); !strings.Contains(out, "schedule:run") {
		t.Fatalf("usage:\n%s", out)
	}
	if out := f.run(t, console.ExitOK, "schedule:run", "--help"); !strings.Contains(out, "cron every minute") {
		t.Fatalf("help:\n%s", out)
	}
	f.run(t, console.ExitUsage, "nope")

	f.app.Schedule = nil
	f.run(t, console.ExitError, "schedule:list")
	f.app.Schedule = func(context.Context) (*vigilo.Schedule, error) { return nil, errors.New("no db") }
	f.run(t, console.ExitError, "schedule:list")
	if !strings.Contains(f.err.String(), "no db") {
		t.Fatalf("stderr: %s", f.err)
	}
}
