---
title: Errors
nav_order: 8
description: "Error codes."
---

# Errors

Everything vigilo returns is an `*vigilo.Error` with a stable `Code`, a message and the error it wraps. Nothing is thrown across a boundary.

```go
res, err := s.Run(ctx)
if errors.Is(err, vigilo.ErrInvalidCron) { ... }  // match by code
switch vigilo.CodeOf(res[0].Err) {                  // or read it
case vigilo.RunPanicked: ...
}
```

| Code | Meaning |
|---|---|
| `INVALID_CONFIG` | a missing `Mailer`, `Dispatcher` or executable, two locked tasks with one name |
| `INVALID_CRON` | the expression is not five valid fields |
| `INVALID_TIME` | a time of day, minute, hour or day of month out of range |
| `INVALID_TIMEZONE` | `Timezone` got a name the system does not know |
| `UNNAMED_TASK` | `OnOneServer` or `WithoutOverlapping` on a `Call` without `Named` |
| `BACKGROUND_UNSUPPORTED` | `RunInBackground` on a `Call` or `Job` |
| `OUTPUT_UNSUPPORTED` | output methods on a `Call` or `Job` |
| `OUTPUT_FAILED` | the output file could not be opened; the task did not run |
| `CACHE_FAILED` | the cache failed taking a lock; the task did not run |
| `RUN_FAILED` | the task returned an error or exited non-zero (wraps it) |
| `RUN_PANICKED` | the task panicked |
| `TASK_NOT_FOUND` | `Test` found no task with that name |
| `JOB_DISPATCH_FAILED` | the `Dispatcher` could not queue the job |
| `PING_FAILED`, `MAIL_FAILED` | logged only; they never fail a task |

The first seven are configuration errors: `Validate`, `Run`, `Work`, `List` and `Test` return them before running anything. The rest describe one run and appear in `Result.Err` and the `TaskFailed` event.
