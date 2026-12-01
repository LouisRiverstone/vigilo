// Package vigilo is Laravel's task scheduler for Go: define every scheduled task in code with
// fluent frequencies and constraints, and run one tick of the scheduler from cron (or let
// Work loop forever).
//
//	s, _ := vigilo.New(vigilo.Config{Cache: cache})
//	s.Call(func(ctx context.Context) error { return prune(ctx) }).Named("prune").Daily().WithoutOverlapping()
//	s.Command("emails:send", "--force").Weekdays().At("08:00").OnOneServer()
//	_, err := s.Run(ctx) // one `schedule:run`; call it every minute
//
// The core depends on nothing but the cron expression parser github.com/robfig/cron/v3. It works
// with any Cache, and ships integrations with perago (queued jobs, shared cache) and migro
// (a database cache table) as separate modules.
package vigilo

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Dispatcher queues a job for Schedule.Job. The perago module adapts a *perago.Manager.
type Dispatcher interface {
	Dispatch(ctx context.Context, job any, queue, connection string) error
}

// CommandRunner runs an application command in-process for Schedule.Command. When nil, a
// command runs as a subprocess: the current executable called with the command name and args,
// like `php artisan <command>`.
type CommandRunner interface {
	RunCommand(ctx context.Context, name string, args []string, out io.Writer) error
}

// Mailer sends EmailOutputTo messages.
type Mailer interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

// Config configures New. Every field is optional.
type Config struct {
	// Cache backs overlap and one-server locks, pause and interrupt. nil uses an in-process
	// MemoryCache, enough for a single server only.
	Cache Cache
	// Namespace prefixes every key vigilo writes to the Cache (locks, pause, interrupt). Services
	// that share one Cache or database set a different Namespace each, so a task name used in two
	// services does not collide and pausing one does not pause the others. Replicas of the same
	// service must share the same value. Empty keeps the bare "vigilo:..." keys.
	Namespace string
	// Timezone interprets cron expressions and Between windows. Defaults to UTC.
	Timezone *time.Location
	// Env is matched by Event.Environments. Defaults to VIGILO_ENV, APP_ENV, then "development".
	Env string
	// Maintenance reports maintenance mode; tasks are skipped unless EvenInMaintenanceMode.
	Maintenance func() bool

	Dispatcher    Dispatcher
	CommandRunner CommandRunner
	Mailer        Mailer
	// Executable is the program Command runs as a subprocess. Defaults to os.Args[0]'s absolute path.
	Executable string
	HTTPClient *http.Client

	Logger *slog.Logger
	Now    func() time.Time
	// Sleep waits d or until ctx ends; replace it in tests with a fake clock.
	Sleep func(ctx context.Context, d time.Duration) error
}

// Schedule is the task registry and runner (Laravel's Schedule facade plus schedule:run).
type Schedule struct {
	cfg   Config
	cache Cache
	env   string
	loc   *time.Location
	log   *slog.Logger
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
	http  *http.Client

	events eventBus

	mu        sync.RWMutex
	tasks     []*Event
	groups    []func(*Event)
	alwaysOne bool
}

// New builds a Schedule from cfg.
func New(cfg Config) (*Schedule, error) {
	s := &Schedule{cfg: cfg, cache: cfg.Cache, loc: cfg.Timezone, log: cfg.Logger, now: cfg.Now, sleep: cfg.Sleep, http: cfg.HTTPClient}
	if s.cache == nil {
		s.cache = NewMemoryCache()
	}
	if s.loc == nil {
		s.loc = time.UTC
	}
	if s.log == nil {
		s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.sleep == nil {
		s.sleep = sleepContext
	}
	if s.http == nil {
		s.http = &http.Client{Timeout: 10 * time.Second}
	}
	s.env = cfg.Env
	for _, k := range []string{"VIGILO_ENV", "APP_ENV"} {
		if s.env == "" {
			s.env = os.Getenv(k)
		}
	}
	if s.env == "" {
		s.env = "development"
	}
	return s, nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Env is the environment name Event.Environments is matched against.
func (s *Schedule) Env() string { return s.env }

// Cache is the cache the scheduler uses for locks and signals.
func (s *Schedule) Cache() Cache { return s.cache }

// Now is the scheduler's clock.
func (s *Schedule) Now() time.Time { return s.now() }

// AlwaysOnOneServer makes every named task run on one server only (Schedule::alwaysOnOneServer).
// Unnamed Call tasks still run on every server.
func (s *Schedule) AlwaysOnOneServer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.alwaysOne = true
}

// Group applies defaults to every task define registers, as Laravel's schedule groups do:
//
//	s.Group(func(e *vigilo.Event) { e.Daily().OnOneServer() }, func(s *vigilo.Schedule) {
//		s.Command("reports:build")
//		s.Command("reports:send")
//	})
func (s *Schedule) Group(defaults func(e *Event), define func(s *Schedule)) {
	s.mu.Lock()
	s.groups = append(s.groups, defaults)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.groups = s.groups[:len(s.groups)-1]
		s.mu.Unlock()
	}()
	define(s)
}

// Call schedules a function (Schedule::call).
func (s *Schedule) Call(fn func(ctx context.Context) error) *Event {
	e := s.add(kindCall, "")
	e.task = func(ctx context.Context, _ io.Writer) error { return fn(ctx) }
	return e
}

// Command schedules an application command (Schedule::command): run in-process through
// Config.CommandRunner, or as a subprocess of the current executable when none is set.
func (s *Schedule) Command(name string, args ...string) *Event {
	e := s.add(kindCommand, strings.Join(append([]string{name}, args...), " "))
	e.task = func(ctx context.Context, out io.Writer) error { return s.runCommand(ctx, name, args, out) }
	return e
}

// Exec schedules an operating system program with arguments, without a shell (Schedule::exec).
func (s *Schedule) Exec(program string, args ...string) *Event {
	e := s.add(kindExec, strings.Join(append([]string{program}, args...), " "))
	e.task = func(ctx context.Context, out io.Writer) error { return execProgram(ctx, out, program, args...) }
	return e
}

// Shell schedules a script run by the system shell (sh -c, cmd /C on Windows). Never interpolate
// untrusted input into script.
func (s *Schedule) Shell(script string) *Event {
	e := s.add(kindExec, script)
	e.task = func(ctx context.Context, out io.Writer) error { return execShell(ctx, out, script) }
	return e
}

// Job schedules a queued job (Schedule::job) through Config.Dispatcher. queue and connection may
// be empty.
func (s *Schedule) Job(job any, queue, connection string) *Event {
	e := s.add(kindJob, fmt.Sprintf("%T", job))
	e.task = func(ctx context.Context, _ io.Writer) error {
		if s.cfg.Dispatcher == nil {
			return Newf(InvalidConfig, "no Dispatcher configured to queue %T", job)
		}
		if err := s.cfg.Dispatcher.Dispatch(ctx, job, queue, connection); err != nil {
			return Wrap(JobDispatchFailed, err, "dispatching %T", job)
		}
		return nil
	}
	return e
}

// Events lists the registered tasks in registration order.
func (s *Schedule) Events() []*Event { return s.snapshot() }

func (s *Schedule) snapshot() []*Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]*Event(nil), s.tasks...)
}

func (s *Schedule) add(k kind, name string) *Event {
	e := &Event{s: s, kind: k, name: name, fields: [5]string{"*", "*", "*", "*", "*"}}
	s.mu.Lock()
	groups := slices.Clone(s.groups)
	s.tasks = append(s.tasks, e)
	s.mu.Unlock()
	for _, apply := range groups {
		apply(e)
	}
	return e
}

func (s *Schedule) oneServer(e *Event) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return e.oneServer || (s.alwaysOne && e.name != "")
}

// Validate reports the first misconfigured task: an invalid cron expression, time or timezone, a
// lock on an unnamed task, background or output on a task that cannot have them, a missing
// Mailer or Dispatcher.
func (s *Schedule) Validate() error {
	tasks := s.snapshot()
	locked := map[string]bool{}
	for _, e := range tasks {
		if e.err != nil {
			return e.err
		}
		if _, err := e.parse(); err != nil {
			return err
		}
		if len(e.emails) > 0 && s.cfg.Mailer == nil {
			return Newf(InvalidConfig, "task %q emails its output but Config.Mailer is nil", e.label())
		}
		if !s.oneServer(e) && !e.overlap {
			continue
		}
		if e.name == "" {
			return Newf(UnnamedTask, "a Call task needs Named(...) to use OnOneServer or WithoutOverlapping")
		}
		if locked[e.name] {
			return Newf(InvalidConfig, "two locked tasks are named %q: give each one a unique Named(...)", e.name)
		}
		locked[e.name] = true
	}
	return nil
}
