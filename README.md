<p align="center">
  <img src="docs/assets/logo.png" alt="vigilo, task scheduler for Go" width="480">
</p>

# vigilo

Laravel's task scheduler for Go. Define every scheduled task in code with fluent frequencies and constraints, and run one tick of the scheduler from cron every minute, or let `schedule:work` loop. Works on its own, and with [perago](https://github.com/LouisRiverstone/perago) (queued jobs, shared cache) and [migro](https://github.com/LouisRiverstone/migro) (database-backed locks) through optional modules.

**Documentation: https://louisriverstone.github.io/vigilo/**

**vigilo** brings [Laravel Task Scheduling](https://laravel.com/docs/13.x/scheduling) to Go: `Call`, `Command`, `Exec`, `Job`, every frequency method (`EveryMinute` … `YearlyOn`, sub-minute tasks), constraints (`Weekdays`, `Between`, `When`, `Skip`, `Environments`, `Timezone`), `WithoutOverlapping`, `OnOneServer`, `RunInBackground`, maintenance and pause, output files and email, before/after/success/failure hooks, pings, events and the `schedule:*` commands. Cron expressions are parsed by [robfig/cron](https://github.com/robfig/cron), the most used cron library in Go; its own run loop is not used, because Laravel's model is one tick per minute.

## Install

Go 1.25+.

```
go get github.com/LouisRiverstone/vigilo@latest
```

vigilo is split into modules, so you only download what you use. The core depends on `robfig/cron/v3` and nothing else.

| Module | `go get` | Brings in |
|---|---|---|
| core | `github.com/LouisRiverstone/vigilo` | `robfig/cron/v3`. Tasks, frequencies, locks, hooks, events, `MemoryCache`, `console` |
| perago | `github.com/LouisRiverstone/vigilo/perago` | [perago](https://github.com/LouisRiverstone/perago): `Wire` hands the scheduler perago's cache, logger and clock, and `Schedule.Job` queues perago jobs |
| migro | `github.com/LouisRiverstone/vigilo/migro` | [migro](https://github.com/LouisRiverstone/migro) and perago's database cache: `Cache(db)` locks in your database, `CreateCacheTable` is the migration |

## A quick look

```go
s, _ := vigilo.New(vigilo.Config{Cache: cache}) // any vigilo.Cache; nil means in-process

s.Call(func(ctx context.Context) error { return sessions.Prune(ctx) }).
	Named("prune-sessions").Daily().WithoutOverlapping()

s.Command("emails:send", "--force").Weekdays().At("08:00").OnOneServer().
	EmailOutputOnFailure("ops@example.com")

s.Exec("pg_dump", "-f", "/backups/db.sql", "app").Named("backup").
	DailyAt("02:30").Timezone("America/Sao_Paulo").SendOutputTo("/var/log/backup.log")

s.Job(&ReportJob{}, "reports", "").Mondays().Between("07:00", "09:00")
```

Run the scheduler from cron, once a minute:

```
* * * * * cd /srv/app && ./app schedule:run >> /dev/null 2>&1
```

or in the foreground (`./app schedule:work`). Embed the commands in your `main`:

```go
func main() {
	app := &console.App{Schedule: func(ctx context.Context) (*vigilo.Schedule, error) { return buildSchedule(ctx) }}
	os.Exit(app.Run(context.Background(), os.Args[1:]))
}
```

`schedule:run`, `schedule:work`, `schedule:list`, `schedule:test`, `schedule:interrupt`, `schedule:clear-cache`, `schedule:pause` and `schedule:continue` are included.

## Things that differ from Laravel

- The fluent builder never returns an error. An invalid argument (a bad cron expression, `DailyAt("25:00")`, an unknown timezone, `RunInBackground` on a `Call`) is kept and reported as an `*vigilo.Error` with a stable `Code` by `Schedule.Validate`, `Run` and `List`, before anything runs.
- A task that returns an error or panics fails with `RUN_FAILED` or `RUN_PANICKED`; it never stops the other tasks. A panicking hook or listener is logged and ignored. Nothing is thrown across a boundary.
- `Exec` runs a program with arguments and no shell. `Shell` runs a script with `sh -c`, and is the one to use for pipes; never put untrusted input in it.
- Locks (`WithoutOverlapping`, `OnOneServer`) need a task name. A cache failure fails the task instead of running it unlocked.
- Day-of-week `7` for Sunday is not accepted (robfig/cron takes `0` only); use `Sundays()` or `0`.

## Documentation

Everything is in [docs/](docs/index.md): [getting started](docs/getting-started.md), [frequencies](docs/frequencies.md), [constraints and locks](docs/constraints-and-locks.md), [hooks, output and events](docs/hooks-and-events.md), [the command line](docs/command-line.md), [perago and migro](docs/integrations.md), [errors](docs/errors.md), [testing](docs/testing.md) and [coming from Laravel](docs/coming-from-laravel.md).

## License

MIT, see [LICENSE](LICENSE).
