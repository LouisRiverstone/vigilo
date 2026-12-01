---
title: Coming from Laravel
nav_order: 10
description: "Laravel scheduling code and its vigilo equivalent."
---

# Coming from Laravel

vigilo follows [Laravel's scheduling documentation](https://laravel.com/docs/13.x/scheduling). Method names are the same in `PascalCase`; this page lists what differs.

| Laravel | vigilo |
|---|---|
| `Schedule::call(fn)` | `s.Call(func(ctx) error)` |
| `Schedule::command('x', ['--force'])` | `s.Command("x", "--force")` |
| `Schedule::exec('node a.js')` | `s.Exec("node", "a.js")`, no shell; `s.Shell(script)` for a shell script |
| `Schedule::job($job, 'q', 'conn')` | `s.Job(job, "q", "conn")` with a `Dispatcher` |
| `->name('x')` | `.Named("x")`; `.Name()` reads it |
| `->dailyAt('13:00')`, `->at('13:00')` | `.DailyAt("13:00")`, `.At("13:00")` |
| `->weeklyOn(1, '8:00')` | `.WeeklyOn(time.Monday, "8:00")` |
| `->days([0, 3])` | `.Days(time.Sunday, time.Wednesday)` |
| `->yearlyOn(6, 1, '17:00')` | `.YearlyOn(time.June, 1, "17:00")` |
| `->hourlyAt([5, 35])` | `.HourlyAt(5, 35)` |
| `->withoutOverlapping(10)` (minutes) | `.WithoutOverlapping(10 * time.Minute)` |
| `->when(fn)`, `->skip(fn)` | `.When(func() bool)`, `.Skip(func() bool)` |
| `->environments(['production'])` | `.Environments("production")` |
| `->timezone('America/New_York')` | `.Timezone("America/New_York")` |
| `->useCache('database')` | `.UseCache(cache)` |
| `->onOneServer()`, `Schedule::alwaysOnOneServer()` | `.OnOneServer()`, `s.AlwaysOnOneServer()` |
| `->runInBackground()` | `.RunInBackground()` |
| `->evenInMaintenanceMode()`, `->evenWhenPaused()` | `.EvenInMaintenanceMode()`, `.EvenWhenPaused()` |
| `->sendOutputTo($f)`, `->appendOutputTo($f)` | `.SendOutputTo(f)`, `.AppendOutputTo(f)` |
| `->emailOutputTo($a)`, `->emailOutputOnFailure($a)` | the same, through `Config.Mailer` |
| `->before(fn)`, `->after(fn)`, `->onSuccess(fn)`, `->onFailure(fn)` | `.Before`, `.After`, `.OnSuccess`, `.OnFailure` |
| `->pingBefore($u)`, `->thenPing($u)`, `->pingOnSuccess`, `->pingOnFailure` and `If` variants | the same names |
| `->group(fn)` | `s.Group(defaults, define)` |
| `ScheduledTaskStarting` … `ScheduledTaskFailed` | `TaskStarting`, `TaskFinished`, `TaskBackgroundFinished`, `TaskSkipped`, `TaskFailed` with `vigilo.Listen` |
| `schedule:run`, `work`, `list`, `test`, `interrupt`, `clear-cache`, `pause`, `continue` | the same, in `console.App` |

## What differs on purpose

- **No exceptions.** Configuration mistakes are reported by `Validate`, before anything runs; a failed run is a `Result` with an `*Error`.
- **`Exec` has no shell.** `Exec("a", "b")` is `exec.Command("a", "b")`, so there is nothing to escape. Pipes and redirects need `Shell`.
- **Locks need names.** Laravel derives a mutex name from the command text, and for a closure `call` it needs `name()` too; vigilo requires `Named` for `Call` and uses the command line or job type otherwise. Two locked tasks with one name are an error.
- **`WithoutOverlapping` takes a `time.Duration`**, not minutes.
- **Cron comes from robfig/cron**: day-of-week `7` is not Sunday, and there are no `@daily`-style descriptors in `Cron`; use `Daily()`.
- **Failed pings never fail a task** and neither do failed emails; both are logged.
- **`schedule:run` exits 1 when a task failed**, which cron monitors can use.
- **No `Artisan::command()->schedule()`**: use `Command` or `Call`.
