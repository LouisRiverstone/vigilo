package vigilo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"time"
)

// Status is the outcome of one due task.
type Status string

const (
	StatusRan     Status = "ran"
	StatusSkipped Status = "skipped"
	StatusFailed  Status = "failed"
)

// Result is what happened to one due task during a run.
type Result struct {
	Name       string
	Expression string
	Status     Status
	// Reason says why a skipped task did not run.
	Reason string
	// Output is what a Command, Exec or Shell task wrote.
	Output   string
	Err      error
	At       time.Time
	Duration time.Duration
}

// Skip reasons.
const (
	ReasonEnvironment = "environment"
	ReasonFilters     = "filters"
	ReasonMaintenance = "maintenance"
	ReasonPaused      = "paused"
	ReasonOverlapping = "overlapping"
	ReasonOtherServer = "another server"
)

const (
	pauseKey     = "vigilo:paused"
	interruptKey = "vigilo:interrupt"
)

// key applies Config.Namespace to a cache key.
func (s *Schedule) key(k string) string {
	if s.cfg.Namespace == "" {
		return k
	}
	return s.cfg.Namespace + ":" + k
}

func (s *Schedule) lockKey(prefix, name string) string {
	if len(name) > 150 {
		sum := sha256.Sum256([]byte(name))
		name = "sha256:" + hex.EncodeToString(sum[:])
	}
	return s.key(prefix + name)
}

// Run is one `schedule:run`: it runs every task due in the current minute, in registration
// order, runs RunInBackground tasks concurrently and waits for them. When a due task repeats
// within the minute (EveryFiveSeconds, ...) Run stays alive until the minute ends.
func (s *Schedule) Run(ctx context.Context) ([]Result, error) {
	return s.runTick(ctx, s.now().Truncate(time.Minute))
}

func (s *Schedule) runTick(ctx context.Context, tick time.Time) ([]Result, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if err := s.cache.Forget(ctx, s.key(interruptKey)); err != nil {
		return nil, Wrap(CacheFailed, err, "clearing the interrupt signal")
	}
	var due, repeating []*Event
	for _, e := range s.snapshot() {
		ok, err := e.IsDue(tick)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		due = append(due, e)
		if e.repeat > 0 {
			repeating = append(repeating, e)
		}
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results []Result
	)
	collect := func(r Result) {
		mu.Lock()
		defer mu.Unlock()
		results = append(results, r)
	}
	for _, e := range due {
		if ctx.Err() != nil {
			break
		}
		s.dispatch(ctx, e, tick, &wg, collect)
	}
	for k := 1; len(repeating) > 0 && k < 60 && ctx.Err() == nil; k++ {
		step := slices.DeleteFunc(slices.Clone(repeating), func(e *Event) bool { return k%e.repeat != 0 })
		if len(step) == 0 {
			continue
		}
		at := tick.Add(time.Duration(k) * time.Second)
		if err := s.sleepUntil(ctx, at); err != nil || s.Interrupted(ctx) {
			break
		}
		for _, e := range step {
			s.dispatch(ctx, e, at, &wg, collect)
		}
	}
	wg.Wait()
	return results, nil
}

func (s *Schedule) sleepUntil(ctx context.Context, at time.Time) error {
	d := at.Sub(s.now())
	if d <= 0 {
		return ctx.Err()
	}
	return s.sleep(ctx, d)
}

// Work runs the scheduler in the foreground: Run at the start of every minute until ctx ends
// (schedule:work). Each tick runs in its own goroutine so a long task never delays the next one.
func (s *Schedule) Work(ctx context.Context) error {
	if err := s.Validate(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	next := s.now().Truncate(time.Minute)
	if next.Before(s.now()) {
		next = next.Add(time.Minute)
	}
	for ; ; next = next.Add(time.Minute) {
		if err := s.sleepUntil(ctx, next); err != nil {
			return nil
		}
		tick := next
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.runTick(ctx, tick); err != nil {
				s.log.Error("vigilo: run", "err", err)
			}
		}()
	}
}

// Test runs the named task now, ignoring its schedule, constraints and locks (schedule:test).
func (s *Schedule) Test(ctx context.Context, name string) (Result, error) {
	if err := s.Validate(); err != nil {
		return Result{}, err
	}
	for _, e := range s.snapshot() {
		if e.name == name {
			return s.execute(ctx, e, s.now(), func() {}), nil
		}
	}
	return Result{}, Newf(TaskNotFound, "no task named %q", name)
}

func (s *Schedule) dispatch(ctx context.Context, e *Event, at time.Time, wg *sync.WaitGroup, collect func(Result)) {
	r := Result{Name: e.name, Expression: e.Expression(), At: at}
	skip := func(reason string) {
		r.Status, r.Reason = StatusSkipped, reason
		s.fire(ctx, TaskSkipped{Event: e, Reason: reason, At: at})
		collect(r)
	}
	if reason := s.skipReason(ctx, e, at); reason != "" {
		skip(reason)
		return
	}
	release, reason, err := s.acquire(ctx, e, at)
	if err != nil {
		r.Status, r.Err = StatusFailed, err
		s.fire(ctx, TaskFailed{Event: e, Result: r, Err: err})
		collect(r)
		return
	}
	if reason != "" {
		skip(reason)
		return
	}
	if !e.background {
		collect(s.execute(ctx, e, at, release))
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		collect(s.execute(ctx, e, at, release))
	}()
}

func (s *Schedule) skipReason(ctx context.Context, e *Event, at time.Time) string {
	if len(e.envs) > 0 && !slices.Contains(e.envs, s.env) {
		return ReasonEnvironment
	}
	if !s.filtersPass(e, at) {
		return ReasonFilters
	}
	if s.cfg.Maintenance != nil && !e.inMaintenance && s.cfg.Maintenance() {
		return ReasonMaintenance
	}
	if !e.whenPaused && s.Paused(ctx) {
		return ReasonPaused
	}
	return ""
}

func (s *Schedule) filtersPass(e *Event, at time.Time) (pass bool) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("vigilo: filter panicked", "task", e.label(), "panic", r)
			pass = false
		}
	}()
	for _, f := range e.filters {
		if !f(at) {
			return false
		}
	}
	for _, f := range e.rejects {
		if f(at) {
			return false
		}
	}
	return true
}

func (e *Event) lockCache() Cache {
	if e.cache != nil {
		return e.cache
	}
	return e.s.cache
}

// acquire takes the one-server and overlap locks. release frees the overlap lock.
func (s *Schedule) acquire(ctx context.Context, e *Event, at time.Time) (release func(), reason string, err error) {
	release = func() {}
	cache := e.lockCache()
	if s.oneServer(e) {
		layout := "200601021504"
		if e.repeat > 0 {
			layout += "05"
		}
		key := s.lockKey("vigilo:server:", e.name) + ":" + at.UTC().Format(layout)
		ok, err := cache.Add(ctx, key, newToken(), time.Hour)
		if err != nil {
			return release, "", Wrap(CacheFailed, err, "task %q: one-server lock", e.label())
		}
		if !ok {
			return release, ReasonOtherServer, nil
		}
	}
	if !e.overlap {
		return release, "", nil
	}
	key, token := s.lockKey("vigilo:overlap:", e.name), newToken()
	ok, err := cache.Add(ctx, key, token, e.overlapTTL)
	if err != nil {
		return release, "", Wrap(CacheFailed, err, "task %q: overlap lock", e.label())
	}
	if !ok {
		return release, ReasonOverlapping, nil
	}
	return func() {
		// The run's context may already be canceled; the lock must still be freed.
		if _, err := cache.ForgetIf(context.WithoutCancel(ctx), key, token); err != nil {
			s.log.Error("vigilo: releasing overlap lock", "task", e.label(), "err", err)
		}
	}, "", nil
}

func (s *Schedule) execute(ctx context.Context, e *Event, at time.Time, release func()) Result {
	defer release()
	r := Result{Name: e.name, Expression: e.Expression(), At: at}
	started := s.now()
	s.fire(ctx, TaskStarting{Event: e, At: at})

	out, buf, closeOut, err := e.output()
	if err != nil {
		return s.finish(ctx, e, r, started, err)
	}
	defer closeOut()
	for _, fn := range e.before {
		s.safely(e, "before hook", func() { fn(ctx) })
	}
	err = s.invoke(ctx, e, out)
	r.Output = buf.String()
	return s.finish(ctx, e, r, started, err)
}

func (s *Schedule) finish(ctx context.Context, e *Event, r Result, started time.Time, err error) Result {
	r.Status = StatusRan
	if err != nil {
		r.Status = StatusFailed
		r.Err = err
		if CodeOf(err) == "" {
			r.Err = Wrap(RunFailed, err, "task %q", e.label())
		}
	}
	r.Duration = s.now().Sub(started)
	for _, h := range e.after {
		if (h.when == onSuccess && err != nil) || (h.when == onFailure && err == nil) {
			continue
		}
		s.safely(e, "after hook", func() { h.fn(ctx, r) })
	}
	if r.Err != nil {
		s.fire(ctx, TaskFailed{Event: e, Result: r, Err: r.Err})
	}
	if e.background {
		s.fire(ctx, TaskBackgroundFinished{Event: e, Result: r})
		return r
	}
	s.fire(ctx, TaskFinished{Event: e, Result: r})
	return r
}

func (s *Schedule) invoke(ctx context.Context, e *Event, out io.Writer) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = Newf(RunPanicked, "task %q panicked: %v", e.label(), p)
		}
	}()
	return e.task(ctx, out)
}

func (s *Schedule) safely(e *Event, what string, fn func()) {
	defer func() {
		if p := recover(); p != nil {
			s.log.Error("vigilo: "+what+" panicked", "task", e.label(), "panic", p)
		}
	}()
	fn()
}

func (s *Schedule) fire(ctx context.Context, event any) {
	s.events.fire(ctx, event, func(p any) { s.log.Error("vigilo: listener panicked", "event", fmt.Sprintf("%T", event), "panic", p) })
}

func (s *Schedule) runCommand(ctx context.Context, name string, args []string, out io.Writer) error {
	if s.cfg.CommandRunner != nil {
		return s.cfg.CommandRunner.RunCommand(ctx, name, args, out)
	}
	exe := s.cfg.Executable
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return Wrap(InvalidConfig, err, "finding the executable that runs %q", name)
		}
	}
	return execProgram(ctx, out, exe, append([]string{name}, args...)...)
}

func execProgram(ctx context.Context, out io.Writer, program string, args ...string) error {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

func execShell(ctx context.Context, out io.Writer, script string) error {
	if runtime.GOOS == "windows" {
		return execProgram(ctx, out, "cmd", "/C", script)
	}
	return execProgram(ctx, out, "sh", "-c", script)
}
