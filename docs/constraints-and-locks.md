---
title: Constraints and locks
nav_order: 4
description: "When, Between, timezones, WithoutOverlapping, OnOneServer, background tasks, maintenance and pause."
---

# Constraints and locks

<details open markdown="block">
  <summary>Table of contents</summary>
  {: .text-delta }
1. TOC
{:toc}
</details>

## Constraints

A due task still has to pass every constraint; one that does not is reported as skipped (`TaskSkipped`, `Result.Reason`).

```go
s.Command("reports:send").Weekdays().Hourly().Between("08:00", "17:00")
s.Command("sync").EveryFiveMinutes().UnlessBetween("02:00", "03:00") // backup window
s.Call(fn).Named("x").When(func() bool { return flags.On("x") })
s.Call(fn).Named("y").Skip(func() bool { return isHoliday() })
s.Command("billing:charge").Daily().Environments("production")
```

| Method | Skips the task when |
|---|---|
| `When(fn)` | `fn` returns false. Several `When` must all return true |
| `Skip(fn)` | `fn` returns true |
| `Between(start, end)` | now is outside the window; `end` before `start` spans midnight |
| `UnlessBetween(start, end)` | now is inside the window |
| `Environments(...)` | `Config.Env` is not listed (defaults to `VIGILO_ENV`, `APP_ENV`, then `development`) |

A panic in a `When` or `Skip` function is logged and skips the task.

## Timezones

`Config.Timezone` (default UTC) interprets every cron expression and `Between` window; `Timezone("America/New_York")` overrides it for one task.

```go
s.Command("report").DailyAt("13:00").Timezone("America/New_York")
```

{: .warning }
Zones with daylight saving time can run a task twice, or skip it, on the day the clock changes. Avoid scheduling in them when you can; UTC never changes.

## Preventing task overlaps

`WithoutOverlapping` takes a lock before the run and frees it after, whether the task succeeded, failed or panicked. A second tick that finds the lock held skips the task (`overlapping`).

```go
s.Command("import").Named("import").EveryFiveMinutes().WithoutOverlapping()
s.Command("import").Named("import").EveryFiveMinutes().WithoutOverlapping(10 * time.Minute)
```

The lock expires after 24 hours, or the duration you pass, so a crashed run does not block the task forever. `schedule:clear-cache` ([`ClearLocks`](command-line.md#schedulerun)) frees the locks that a crash left behind. The task needs a [name](getting-started.md#define-tasks).

## Running on one server

When several servers run the same scheduler, `OnOneServer` lets the first one that takes an atomic lock for this minute run the task; the others skip it (`another server`).

```go
s.Command("report:generate").Named("report").Fridays().At("17:00").OnOneServer()
s.AlwaysOnOneServer() // every named task
```

{: .warning }
The `Cache` must be shared by every server and atomic: the database ([migro](integrations.md#migro)), or Redis through [perago](integrations.md#perago). `MemoryCache`, the default, works inside one process only, and nothing in vigilo can tell the difference.

The lock is taken per minute of the clock, so keep the servers' clocks in sync (NTP); servers a minute apart would each run the task.

### Several services on one cache

Services that share one cache or database, such as microservices on the same Postgres, must not share lock keys: two services that both define a task called `cleanup` would make one of them skip it as `another server`, and `schedule:pause` in one would pause all of them. Give each service its own `Namespace`; replicas of one service use the same value.

```go
s, _ := vigilo.New(vigilo.Config{Cache: cache, Namespace: "billing"})
```

Every key (one-server and overlap locks, pause, interrupt) is prefixed with `billing:`. Empty, the default, keeps the bare `vigilo:...` keys, so existing deployments are unaffected.

Unnamed `Call` tasks cannot be locked: `OnOneServer` on one is a `UNNAMED_TASK` error, and `AlwaysOnOneServer` leaves them running everywhere. `UseCache` picks the cache for one task's locks.

## Groups

```go
s.Group(func(e *vigilo.Event) { e.Daily().OnOneServer() }, func(s *vigilo.Schedule) {
	s.Command("reports:build")
	s.Command("reports:send").At("06:00")
})
```

The first function configures every task the second one defines, before the task's own calls.

## Background tasks

Tasks run one after another, in the order they were defined. `RunInBackground` runs a task concurrently with the rest; `Run` still waits for it before it returns. Like Laravel's, it exists for `Command`, `Exec` and `Shell` tasks only (`BACKGROUND_UNSUPPORTED` otherwise). A finished background task fires `TaskBackgroundFinished` instead of `TaskFinished`.

## Maintenance mode and pause

Set `Config.Maintenance` to a function that reports your app's maintenance mode: while it returns true every task is skipped (`maintenance`), except those marked `EvenInMaintenanceMode()`.

`schedule:pause` ([`Pause`](command-line.md)) skips every task (`paused`) except those marked `EvenWhenPaused()`, on every server that shares the cache, until `schedule:continue`. A cache outage never counts as paused.
