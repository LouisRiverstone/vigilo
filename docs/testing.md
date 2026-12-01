---
title: Testing
nav_order: 9
description: "Fake clock and in-process runs."
---

# Testing

Nothing in vigilo waits on the real clock unless you let it. `Config.Now` and `Config.Sleep` replace the clock, and `Run` takes the minute from `Now`, so a test sets the time and calls `Run`:

```go
now := time.Date(2026, 3, 3, 13, 0, 0, 0, time.UTC)
s, _ := vigilo.New(vigilo.Config{Now: func() time.Time { return now }})

ran := false
s.Call(func(context.Context) error { ran = true; return nil }).Named("x").DailyAt("13:00")

results, err := s.Run(ctx)
// ran == true, results[0].Status == vigilo.StatusRan
```

- A task due at another minute is simply absent from the results; a due task that did not run is `StatusSkipped` with a `Reason`.
- `s.Test(ctx, "x")` runs a task ignoring its schedule.
- `s.List()` returns each task's next due time without running anything.
- Sub-minute tasks and `Work` sleep through `Config.Sleep`. Pass a function that advances your fake clock instead of waiting (see `fakeClock` in [`vigilo_test.go`](https://github.com/LouisRiverstone/vigilo/blob/main/vigilo_test.go)). Honor `ctx` in it, as the real one does.
- `Config.CommandRunner`, `Dispatcher` and `Mailer` are interfaces: pass recorders.
- Two schedulers sharing one `MemoryCache` simulate two servers for `OnOneServer`.
- `MemoryCache.SetClock` expires locks without sleeping.
