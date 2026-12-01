---
title: Hooks, output and events
nav_order: 5
description: "Before and after hooks, pings, task output and the scheduler events."
---

# Hooks, output and events

<details open markdown="block">
  <summary>Table of contents</summary>
  {: .text-delta }
1. TOC
{:toc}
</details>

## Hooks

```go
s.Command("emails:send").Daily().
	Before(func(ctx context.Context) { log.Println("starting") }).
	After(func(ctx context.Context, r vigilo.Result) { log.Println("done:", r.Output) }).
	OnSuccess(func(ctx context.Context, r vigilo.Result) { notify("ok") }).
	OnFailure(func(ctx context.Context, r vigilo.Result) { notify("failed: " + r.Err.Error()) })
```

`Before` runs first. The after hooks run in the order you added them: `After` always, `OnSuccess` only when the task returned no error, `OnFailure` only when it did. `Result.Output` holds what a `Command`, `Exec` or `Shell` task wrote, and `Result.Err` is an [`*vigilo.Error`](errors.md). A panicking hook is logged and the next one still runs.

## Pings

vigilo requests a URL (GET, 10 second timeout, `Config.HTTPClient` replaces the client) for services such as Healthchecks.io or Cronitor:

```go
s.Command("backup").Daily().
	PingBefore("https://hc.example.com/ping/abc/start").
	PingOnSuccess("https://hc.example.com/ping/abc").
	PingOnFailure("https://hc.example.com/ping/abc/fail")
```

| Method | When |
|---|---|
| `PingBefore(url)` | before the task |
| `ThenPing(url)` | after the task, whatever the outcome |
| `PingOnSuccess(url)`, `PingOnFailure(url)` | after a success, after a failure |
| `PingBeforeIf(cond, url)`, `ThenPingIf`, `PingOnSuccessIf`, `PingOnFailureIf` | the same, only when `cond` is true |

A failed ping is logged (`PING_FAILED`) and never fails the task.

## Task output

For `Command`, `Exec` and `Shell` tasks (`OUTPUT_UNSUPPORTED` on the others), vigilo captures stdout and stderr together into `Result.Output`, and can also:

| Method | Does |
|---|---|
| `SendOutputTo(path)` | write the output to a file, replacing it on each run |
| `AppendOutputTo(path)` | append it |
| `EmailOutputTo(addresses...)` | mail it after every run, through `Config.Mailer` |
| `EmailOutputOnFailure(addresses...)` | mail it only when the task fails |

`Result.Output` keeps the first 1 MiB and ends with `[output truncated]` after that; the file always gets everything. Output files are created with mode `0600`. If the file cannot be opened the task fails with `OUTPUT_FAILED` and does not run. `Mailer` is a one-method interface (`Send(ctx, to, subject, body) error`); `Validate` rejects a task that emails its output when none is configured. The subject is `Scheduled Job Output For [name]`.

## Events

```go
unsubscribe := vigilo.Listen(s, func(ctx context.Context, e vigilo.TaskFailed) {
	alert(e.Event.Name(), e.Err)
})
```

| Event | Fires | Laravel |
|---|---|---|
| `TaskStarting{Event, At}` | before the before hooks | `ScheduledTaskStarting` |
| `TaskFinished{Event, Result}` | after a foreground task, whatever the outcome | `ScheduledTaskFinished` |
| `TaskBackgroundFinished{Event, Result}` | after a background task | `ScheduledBackgroundTaskFinished` |
| `TaskSkipped{Event, Reason, At}` | a due task did not run | `ScheduledTaskSkipped` |
| `TaskFailed{Event, Result, Err}` | the task returned an error or panicked | `ScheduledTaskFailed` |

Skip reasons are `environment`, `filters`, `maintenance`, `paused`, `overlapping` and `another server`. A panicking listener is logged and ignored.
