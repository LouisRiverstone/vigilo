package vigilo

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

type kind int

const (
	kindCall kind = iota
	kindCommand
	kindExec
	kindJob
)

type when int

const (
	always when = iota
	onSuccess
	onFailure
)

type hook struct {
	when when
	fn   func(ctx context.Context, r Result)
}

// Event is one scheduled task and its fluent configuration (Illuminate\Console\Scheduling\Event).
// The builder never returns an error: the first invalid argument is kept and reported by
// Schedule.Validate, Run and List as an *Error.
type Event struct {
	s    *Schedule
	kind kind
	name string
	task func(ctx context.Context, out io.Writer) error
	err  error

	fields                                                    [5]string
	repeat                                                    int // seconds, for sub-minute tasks
	loc                                                       *time.Location
	parsed                                                    cron.Schedule
	parseMu                                                   sync.Mutex // the ticks of Work may overlap
	filters                                                   []func(at time.Time) bool
	rejects                                                   []func(at time.Time) bool
	envs                                                      []string
	cache                                                     Cache
	oneServer, overlap, background, inMaintenance, whenPaused bool
	overlapTTL                                                time.Duration

	before []func(ctx context.Context)
	after  []hook

	outPath, outAppend string
	emails             []string
	emailOnFailure     bool
}

func (e *Event) fail(err *Error) {
	if e.err == nil {
		e.err = err
	}
}

// Named sets the task's name (Laravel's name()). Locks need one; Command, Exec, Shell and Job
// tasks default to their command line or job type.
func (e *Event) Named(name string) *Event { e.name = name; return e }

// Name is the task's name, "" for an unnamed Call.
func (e *Event) Name() string { return e.name }

func (e *Event) label() string {
	if e.name == "" {
		return "(unnamed call)"
	}
	return e.name
}

// Expression is the five-field cron expression.
func (e *Event) Expression() string { return strings.Join(e.fields[:], " ") }

// RepeatEvery is the sub-minute interval in seconds, 0 for none.
func (e *Event) RepeatEvery() int { return e.repeat }

func (e *Event) location() *time.Location {
	if e.loc != nil {
		return e.loc
	}
	return e.s.loc
}

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func (e *Event) parse() (cron.Schedule, error) {
	e.parseMu.Lock()
	defer e.parseMu.Unlock()
	if e.parsed != nil {
		return e.parsed, nil
	}
	sched, err := parser.Parse(e.Expression())
	if err != nil {
		return nil, Wrap(InvalidCron, err, "task %q: %q", e.label(), e.Expression())
	}
	e.parsed = sched
	return sched, nil
}

func (e *Event) invalidate() {
	e.parseMu.Lock()
	e.parsed = nil
	e.parseMu.Unlock()
}

func (e *Event) splice(pos int, value string) *Event {
	e.fields[pos] = value
	e.invalidate()
	return e
}

// Cron sets the whole five-field cron expression: minute hour day-of-month month day-of-week.
func (e *Event) Cron(expression string) *Event {
	f := strings.Fields(expression)
	if len(f) != 5 {
		e.fail(Newf(InvalidCron, "%q needs five fields", expression))
		return e
	}
	copy(e.fields[:], f)
	e.invalidate()
	return e
}

// IsDue reports whether the cron expression matches the minute of at, in the task's timezone.
// It ignores constraints; those are checked when the task runs.
func (e *Event) IsDue(at time.Time) (bool, error) {
	if e.err != nil {
		return false, e.err
	}
	sched, err := e.parse()
	if err != nil {
		return false, err
	}
	local := at.In(e.location()).Truncate(time.Minute)
	return sched.Next(local.Add(-time.Second)).Equal(local), nil
}

// NextRun is the next minute after at the cron expression matches.
func (e *Event) NextRun(at time.Time) (time.Time, error) {
	if e.err != nil {
		return time.Time{}, e.err
	}
	sched, err := e.parse()
	if err != nil {
		return time.Time{}, err
	}
	return sched.Next(at.In(e.location())), nil
}

// Timezone interprets the task's times in an IANA zone ("America/New_York"). Avoid it when you
// can: a zone with daylight saving time may run a task twice or skip it on the change.
func (e *Event) Timezone(name string) *Event {
	loc, err := time.LoadLocation(name)
	if err != nil {
		e.fail(Wrap(InvalidTimezone, err, "task %q", e.label()))
		return e
	}
	e.loc = loc
	return e
}

// When runs the task only while fn returns true. Chained When filters must all pass.
func (e *Event) When(fn func() bool) *Event {
	e.filters = append(e.filters, func(time.Time) bool { return fn() })
	return e
}

// Skip skips the task while fn returns true.
func (e *Event) Skip(fn func() bool) *Event {
	e.rejects = append(e.rejects, func(time.Time) bool { return fn() })
	return e
}

// Between runs the task only inside the window; end before start spans midnight. Times are "15:04".
func (e *Event) Between(start, end string) *Event {
	if in, ok := e.window(start, end); ok {
		e.filters = append(e.filters, in)
	}
	return e
}

// UnlessBetween skips the task inside the window.
func (e *Event) UnlessBetween(start, end string) *Event {
	if in, ok := e.window(start, end); ok {
		e.rejects = append(e.rejects, in)
	}
	return e
}

func (e *Event) window(start, end string) (func(time.Time) bool, bool) {
	from, err := parseClock(start)
	if err != nil {
		e.fail(err)
		return nil, false
	}
	to, err := parseClock(end)
	if err != nil {
		e.fail(err)
		return nil, false
	}
	return func(at time.Time) bool {
		l := at.In(e.location())
		n := l.Hour()*3600 + l.Minute()*60 + l.Second()
		if from.seconds() <= to.seconds() {
			return n >= from.seconds() && n <= to.seconds()
		}
		return n >= from.seconds() || n <= to.seconds()
	}, true
}

// Environments limits the task to the listed environments (Config.Env).
func (e *Event) Environments(envs ...string) *Event { e.envs = append(e.envs, envs...); return e }

// WithoutOverlapping skips a run while the previous one still holds its lock. expiry is how long a
// lock survives a crashed run (default 24h); schedule:clear-cache clears them. The task needs a name.
func (e *Event) WithoutOverlapping(expiry ...time.Duration) *Event {
	e.overlap = true
	e.overlapTTL = 24 * time.Hour
	if len(expiry) > 0 && expiry[0] > 0 {
		e.overlapTTL = expiry[0]
	}
	return e
}

// OnOneServer runs the task on one server per tick; every server must share one Cache. The task
// needs a name.
func (e *Event) OnOneServer() *Event { e.oneServer = true; return e }

// UseCache picks the cache that holds this task's locks.
func (e *Event) UseCache(c Cache) *Event { e.cache = c; return e }

// RunInBackground runs the task concurrently instead of one after another. Command, Exec and
// Shell tasks only, as in Laravel.
func (e *Event) RunInBackground() *Event {
	if e.kind != kindCommand && e.kind != kindExec {
		e.fail(Newf(BackgroundUnsupported, "task %q: only Command, Exec and Shell tasks run in the background", e.label()))
		return e
	}
	e.background = true
	return e
}

// EvenInMaintenanceMode runs the task while Config.Maintenance reports maintenance.
func (e *Event) EvenInMaintenanceMode() *Event { e.inMaintenance = true; return e }

// EvenWhenPaused runs the task while the scheduler is paused (schedule:pause).
func (e *Event) EvenWhenPaused() *Event { e.whenPaused = true; return e }

func (e *Event) needsOutput(what string) bool {
	if e.kind == kindCommand || e.kind == kindExec {
		return true
	}
	e.fail(Newf(OutputUnsupported, "task %q: %s works with Command, Exec and Shell tasks only", e.label(), what))
	return false
}

// SendOutputTo writes the task's output to path, replacing it on each run.
func (e *Event) SendOutputTo(path string) *Event {
	if e.needsOutput("SendOutputTo") {
		e.outPath, e.outAppend = path, ""
	}
	return e
}

// AppendOutputTo appends the task's output to path.
func (e *Event) AppendOutputTo(path string) *Event {
	if e.needsOutput("AppendOutputTo") {
		e.outPath, e.outAppend = path, "append"
	}
	return e
}

// EmailOutputTo mails the task's output through Config.Mailer after every run.
func (e *Event) EmailOutputTo(to ...string) *Event {
	if e.needsOutput("EmailOutputTo") {
		e.emails, e.emailOnFailure = to, false
		e.mail()
	}
	return e
}

// EmailOutputOnFailure mails the task's output only when it fails.
func (e *Event) EmailOutputOnFailure(to ...string) *Event {
	if e.needsOutput("EmailOutputOnFailure") {
		e.emails, e.emailOnFailure = to, true
		e.mail()
	}
	return e
}

func (e *Event) mail() {
	w := always
	if e.emailOnFailure {
		w = onFailure
	}
	e.after = append(e.after, hook{when: w, fn: func(ctx context.Context, r Result) {
		if e.s.cfg.Mailer == nil || len(e.emails) == 0 {
			return
		}
		subject := "Scheduled Job Output For [" + e.label() + "]"
		if err := e.s.cfg.Mailer.Send(ctx, e.emails, subject, r.Output); err != nil {
			e.s.log.Error("vigilo: mailing task output", "task", e.label(), "err", Wrap(MailFailed, err, "task %q", e.label()))
		}
	}})
}

// Before runs fn before the task.
func (e *Event) Before(fn func(ctx context.Context)) *Event {
	e.before = append(e.before, fn)
	return e
}

// After runs fn after the task, whatever its outcome.
func (e *Event) After(fn func(ctx context.Context, r Result)) *Event {
	e.after = append(e.after, hook{when: always, fn: fn})
	return e
}

// OnSuccess runs fn after the task succeeded.
func (e *Event) OnSuccess(fn func(ctx context.Context, r Result)) *Event {
	e.after = append(e.after, hook{when: onSuccess, fn: fn})
	return e
}

// OnFailure runs fn after the task failed.
func (e *Event) OnFailure(fn func(ctx context.Context, r Result)) *Event {
	e.after = append(e.after, hook{when: onFailure, fn: fn})
	return e
}

// PingBefore requests url (GET) before the task.
func (e *Event) PingBefore(url string) *Event {
	return e.Before(func(ctx context.Context) { e.s.ping(ctx, url) })
}

// ThenPing requests url after the task, whatever its outcome.
func (e *Event) ThenPing(url string) *Event {
	return e.After(func(ctx context.Context, _ Result) { e.s.ping(ctx, url) })
}

// PingOnSuccess requests url after the task succeeded.
func (e *Event) PingOnSuccess(url string) *Event {
	return e.OnSuccess(func(ctx context.Context, _ Result) { e.s.ping(ctx, url) })
}

// PingOnFailure requests url after the task failed.
func (e *Event) PingOnFailure(url string) *Event {
	return e.OnFailure(func(ctx context.Context, _ Result) { e.s.ping(ctx, url) })
}

// PingBeforeIf is PingBefore when cond holds.
func (e *Event) PingBeforeIf(cond bool, url string) *Event {
	if cond {
		return e.PingBefore(url)
	}
	return e
}

// ThenPingIf is ThenPing when cond holds.
func (e *Event) ThenPingIf(cond bool, url string) *Event {
	if cond {
		return e.ThenPing(url)
	}
	return e
}

// PingOnSuccessIf is PingOnSuccess when cond holds.
func (e *Event) PingOnSuccessIf(cond bool, url string) *Event {
	if cond {
		return e.PingOnSuccess(url)
	}
	return e
}

// PingOnFailureIf is PingOnFailure when cond holds.
func (e *Event) PingOnFailureIf(cond bool, url string) *Event {
	if cond {
		return e.PingOnFailure(url)
	}
	return e
}

func (s *Schedule) ping(ctx context.Context, url string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err == nil {
		var resp *http.Response
		if resp, err = s.http.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
		}
	}
	if err != nil {
		s.log.Error("vigilo: ping", "err", Wrap(PingFailed, err, "GET %s", url))
	}
}

// output returns the writer a run writes to, the buffer holding its output and a close func.
func (e *Event) output() (io.Writer, *capBuffer, func(), error) {
	buf := &capBuffer{}
	if e.outPath == "" {
		return buf, buf, func() {}, nil
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if e.outAppend != "" {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(e.outPath, flags, 0o600)
	if err != nil {
		return nil, nil, nil, Wrap(OutputFailed, err, "task %q: opening %s", e.label(), e.outPath)
	}
	return io.MultiWriter(buf, f), buf, func() { _ = f.Close() }, nil
}

// maxOutput bounds the output a run keeps in memory; a task writing to SendOutputTo still gets
// all of it in the file.
const maxOutput = 1 << 20

// capBuffer keeps the first maxOutput bytes a task writes and drops the rest.
type capBuffer struct {
	buf       bytes.Buffer
	truncated bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	room := maxOutput - c.buf.Len()
	switch {
	case len(p) <= room:
		c.buf.Write(p)
	case room > 0:
		c.buf.Write(p[:room])
		c.truncated = true
	default:
		c.truncated = true
	}
	return len(p), nil
}

func (c *capBuffer) String() string {
	if c.truncated {
		return c.buf.String() + "\n[output truncated]\n"
	}
	return c.buf.String()
}
