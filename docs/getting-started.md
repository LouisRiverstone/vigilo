---
title: Getting started
nav_order: 2
description: "Install vigilo, define tasks and run the scheduler."
---

# Getting started

## Install

Go 1.25 or newer.

```
go get github.com/LouisRiverstone/vigilo@latest
```

| Module | `go get` | Brings in |
|---|---|---|
| core | `github.com/LouisRiverstone/vigilo` | `robfig/cron/v3`: tasks, frequencies, locks, hooks, events, `MemoryCache`, `console` |
| perago | `github.com/LouisRiverstone/vigilo/perago` | [perago](https://github.com/LouisRiverstone/perago) |
| migro | `github.com/LouisRiverstone/vigilo/migro` | [migro](https://github.com/LouisRiverstone/migro) and perago's database cache |

{: .note }
**perago and migro are optional.** The core never imports them. Add a module only on a project that already uses the library ([perago and migro](integrations.md)).

## Define tasks

Laravel keeps them in `routes/console.php`; keep yours in one function that builds the scheduler:

```go
func buildSchedule(ctx context.Context) (*vigilo.Schedule, error) {
	s, err := vigilo.New(vigilo.Config{Cache: cache, Timezone: time.UTC})
	if err != nil {
		return nil, err
	}

	s.Call(func(ctx context.Context) error { return sessions.Prune(ctx) }).Named("prune-sessions").Daily()
	s.Command("emails:send", "--force").Weekdays().At("08:00")
	s.Exec("pg_dump", "-f", "/backups/db.sql", "app").Named("backup").DailyAt("02:30")
	s.Shell("tar czf /backups/files.tgz /srv/files | gpg -c ...").Named("files").Weekly()
	s.Job(&ReportJob{}, "reports", "").Mondays().Between("07:00", "09:00")
	return s, s.Validate()
}
```

| Method | Laravel | Runs |
|---|---|---|
| `Call(fn)` | `Schedule::call` | a `func(ctx) error` |
| `Command(name, args...)` | `Schedule::command` | an application command: in-process through `Config.CommandRunner`, otherwise a subprocess of the current executable, like `php artisan name` (`Config.Executable` changes the program) |
| `Exec(program, args...)` | `Schedule::exec` | an operating system program, without a shell |
| `Shell(script)` | `Schedule::exec('a \| b')` | a script through `sh -c` (`cmd /C` on Windows) |
| `Job(job, queue, connection)` | `Schedule::job` | a queued job, through `Config.Dispatcher` |

`Command`, `Exec`, `Shell` and `Job` tasks are named after their command line or job type. A `Call` has no name; give it one with `Named` when you use a lock, `Test`, or want it in logs.

## Run the scheduler

Call `Run` once a minute. Under cron:

```
* * * * * cd /srv/app && ./app schedule:run >> /dev/null 2>&1
```

with the [`console`](command-line.md) package embedded in your `main`. Or run in the foreground, which is what you want in a container or while developing:

```
./app schedule:work
```

From code, `s.Run(ctx)` runs one tick and returns a `[]Result`; `s.Work(ctx)` loops until `ctx` ends.

## Validate early

The builder never returns an error. The first invalid argument stays on the task and `Schedule.Validate` (also called by `Run`, `Work`, `List` and `Test`) returns it as an [`*vigilo.Error`](errors.md), before any task runs. Call `Validate` at the end of the function that builds the scheduler, so a typo fails the deploy, not the 3 a.m. run.

## Sub-minute tasks

Cron cannot run more than once a minute; vigilo's `Run` can. With a task such as `EveryTenSeconds()` due, `Run` stays alive until the end of the minute and runs it at seconds 0, 10, ... 50. Prefer dispatching a job, or `RunInBackground`, for these: a slow foreground task delays the steps after it. `schedule:interrupt` stops a waiting `Run` before its next step, which you want after a deploy.
