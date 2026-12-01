---
title: The command line
nav_order: 6
description: "schedule:run, work, list, test, interrupt, clear-cache, pause and continue."
---

# The command line

The `console` package gives your binary Laravel's `schedule:*` commands. vigilo has no standalone binary: your schedule is Go code, so the commands live in your program.

```go
import "github.com/LouisRiverstone/vigilo/console"

func main() {
	app := &console.App{Schedule: func(ctx context.Context) (*vigilo.Schedule, error) { return buildSchedule(ctx) }}
	os.Exit(app.Run(context.Background(), os.Args[1:]))
}
```

`App.Out` and `App.Err` default to stdout and stderr. `Schedule` builds the scheduler for each invocation.

| Command | Does |
|---|---|
| `schedule:run` | run the tasks due this minute; exits 1 when one failed. Call it from cron every minute |
| `schedule:work` | run in the foreground every minute until Ctrl+C or SIGTERM |
| `schedule:list` | every task with its cron expression and next due time |
| `schedule:test <name>` | run one task now, ignoring its schedule, constraints and locks |
| `schedule:interrupt` | tell running `schedule:run` processes to stop before their next sub-minute step; call it after a deploy |
| `schedule:clear-cache` | free the without-overlapping locks (`Schedule.ClearLocks`) |
| `schedule:pause` | skip every task that is not `EvenWhenPaused` |
| `schedule:continue` | undo `schedule:pause` |

`schedule:run` prints one line per due task:

```
  13:00:00  prune-sessions  DONE 12ms
  13:00:00  reports:send  SKIPPED (overlapping)
  13:00:00  backup  FAIL 2.1s: vigilo: RUN_FAILED: task "backup": exit status 1
```

## The commands as methods

Every command is a method of `*vigilo.Schedule` too: `Run`, `Work`, `List`, `Test`, `Interrupt`, `ClearLocks`, `Pause`, `Resume`. Use them from your own CLI (cobra, urfave/cli) if you have one.

## Running `Command` tasks

`Command("emails:send", "--force")` has to run something. With `Config.CommandRunner` it runs in-process; with none it runs the current executable as `app emails:send --force`, so a `main` that already dispatches those names (your cobra root, or `console.App`) just works. `Config.Executable` picks another program.
