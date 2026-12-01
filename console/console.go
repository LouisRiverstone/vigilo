// Package console is the artisan-style command line for vigilo: schedule:run, schedule:work,
// schedule:list, schedule:test, schedule:interrupt, schedule:clear-cache, schedule:pause and
// schedule:continue. Embed it in your app's main:
//
//	func main() {
//		app := &console.App{Schedule: func(ctx context.Context) (*vigilo.Schedule, error) { return buildSchedule(ctx) }}
//		os.Exit(app.Run(context.Background(), os.Args[1:]))
//	}
//
// and call `myapp schedule:run` from cron every minute, or run `myapp schedule:work`.
package console

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/LouisRiverstone/vigilo"
)

// Exit codes returned by Run.
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// App wires the commands to your application.
type App struct {
	// Schedule builds the scheduler on demand.
	Schedule func(ctx context.Context) (*vigilo.Schedule, error)

	Out, Err io.Writer
}

func (a *App) defaults() {
	if a.Out == nil {
		a.Out = os.Stdout
	}
	if a.Err == nil {
		a.Err = os.Stderr
	}
}

type command struct {
	usage   string
	summary string
	run     func(c *call) int
}

type call struct {
	app   *App
	ctx   context.Context
	args  []string
	sched *vigilo.Schedule
}

func (c *call) printf(format string, args ...any) { _, _ = fmt.Fprintf(c.app.Out, format, args...) }

func (c *call) errorf(format string, args ...any) {
	_, _ = fmt.Fprintf(c.app.Err, "error: "+format+"\n", args...)
}

func (a *App) commands() map[string]command {
	return map[string]command{
		"schedule:run":         {"schedule:run", "Run the tasks that are due this minute (call it from cron every minute)", run},
		"schedule:work":        {"schedule:work", "Run the scheduler in the foreground, every minute, until interrupted", work},
		"schedule:list":        {"schedule:list", "List the tasks and when each is next due", list},
		"schedule:test":        {"schedule:test <name>", "Run one task now, ignoring its schedule and constraints", test},
		"schedule:interrupt":   {"schedule:interrupt", "Stop running schedule:run processes before their next sub-minute step (after a deploy)", interrupt},
		"schedule:clear-cache": {"schedule:clear-cache", "Free the without-overlapping locks, such as ones a crash left behind", clearCache},
		"schedule:pause":       {"schedule:pause", "Pause every task that is not EvenWhenPaused", pause},
		"schedule:continue":    {"schedule:continue", "Resume a paused scheduler", resume},
	}
}

// Run executes a command line (without the program name) and returns the exit status.
func (a *App) Run(ctx context.Context, args []string) int {
	a.defaults()
	cmds := a.commands()
	if len(args) == 0 || args[0] == "list" || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		a.usage(cmds)
		return ExitOK
	}
	cmd, ok := cmds[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(a.Err, "unknown command %q\n\n", args[0])
		a.usage(cmds)
		return ExitUsage
	}
	for _, arg := range args[1:] {
		if arg == "--help" {
			_, _ = fmt.Fprintf(a.Out, "%s\n\n  %s\n", cmd.usage, cmd.summary)
			return ExitOK
		}
	}
	if a.Schedule == nil {
		_, _ = fmt.Fprintln(a.Err, "error: no scheduler configured (App.Schedule)")
		return ExitError
	}
	s, err := a.Schedule(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(a.Err, "error: %v\n", err)
		return ExitError
	}
	return cmd.run(&call{app: a, ctx: ctx, args: args[1:], sched: s})
}

func (a *App) usage(cmds map[string]command) {
	names := make([]string, 0, len(cmds))
	for n := range cmds {
		names = append(names, n)
	}
	sort.Strings(names)
	_, _ = fmt.Fprintln(a.Out, "vigilo: Laravel-style task scheduler for Go\n\nCommands:")
	for _, n := range names {
		_, _ = fmt.Fprintf(a.Out, "  %-22s %s\n", n, cmds[n].summary)
	}
}

func run(c *call) int {
	results, err := c.sched.Run(c.ctx)
	if err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	if len(results) == 0 {
		c.printf("No scheduled commands are ready to run.\n")
		return ExitOK
	}
	status := ExitOK
	for _, r := range results {
		name := r.Name
		if name == "" {
			name = "(unnamed call)"
		}
		switch r.Status {
		case vigilo.StatusSkipped:
			c.printf("  %s  %s  SKIPPED (%s)\n", r.At.Format("15:04:05"), name, r.Reason)
		case vigilo.StatusFailed:
			status = ExitError
			c.printf("  %s  %s  FAIL %s: %v\n", r.At.Format("15:04:05"), name, r.Duration.Round(time.Millisecond), r.Err)
		default:
			c.printf("  %s  %s  DONE %s\n", r.At.Format("15:04:05"), name, r.Duration.Round(time.Millisecond))
		}
	}
	return status
}

func work(c *call) int {
	ctx, stop := signal.NotifyContext(c.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	c.printf("Running scheduled tasks every minute. Press Ctrl+C to stop.\n")
	if err := c.sched.Work(ctx); err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	return ExitOK
}

func list(c *call) int {
	rows, err := c.sched.List()
	if err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	if len(rows) == 0 {
		c.printf("No scheduled tasks have been defined.\n")
		return ExitOK
	}
	w := tabwriter.NewWriter(c.app.Out, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		expr := r.Expression
		if r.RepeatEvery > 0 {
			expr = fmt.Sprintf("%s (every %ds)", expr, r.RepeatEvery)
		}
		name := r.Name
		if name == "" {
			name = "(unnamed call)"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\tNext due: %s\n", expr, name, r.NextDue.Format("2006-01-02 15:04 MST"))
	}
	_ = w.Flush()
	return ExitOK
}

func test(c *call) int {
	if len(c.args) == 0 {
		c.errorf("usage: schedule:test <name>")
		return ExitUsage
	}
	name := strings.Join(c.args, " ")
	r, err := c.sched.Test(c.ctx, name)
	if err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	if r.Output != "" {
		c.printf("%s", r.Output)
		if !strings.HasSuffix(r.Output, "\n") {
			c.printf("\n")
		}
	}
	if r.Status == vigilo.StatusFailed {
		c.errorf("%v", r.Err)
		return ExitError
	}
	c.printf("%s: DONE %s\n", name, r.Duration.Round(time.Millisecond))
	return ExitOK
}

func interrupt(c *call) int {
	if err := c.sched.Interrupt(c.ctx); err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	c.printf("Broadcasting schedule interrupt signal.\n")
	return ExitOK
}

func clearCache(c *call) int {
	n, err := c.sched.ClearLocks(c.ctx)
	if err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	c.printf("Cleared %d overlap lock(s).\n", n)
	return ExitOK
}

func pause(c *call) int {
	if err := c.sched.Pause(c.ctx); err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	c.printf("Scheduler paused.\n")
	return ExitOK
}

func resume(c *call) int {
	if err := c.sched.Resume(c.ctx); err != nil {
		c.errorf("%v", err)
		return ExitError
	}
	c.printf("Scheduler resumed.\n")
	return ExitOK
}
