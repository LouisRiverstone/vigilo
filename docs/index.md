---
title: Home
nav_order: 1
description: "Laravel's task scheduler for Go."
permalink: /
---

# vigilo

![vigilo, task scheduler for Go]({{ '/assets/logo.png' | relative_url }}){: width="480" }

vigilo is [Laravel Task Scheduling](https://laravel.com/docs/13.x/scheduling) for Go. You define every scheduled task in one place, in code, with fluent frequencies and constraints, and run a single tick of the scheduler from cron every minute, or let `schedule:work` loop in the foreground.

```go
s, _ := vigilo.New(vigilo.Config{})

s.Call(func(ctx context.Context) error { return sessions.Prune(ctx) }).
	Named("prune-sessions").Daily().WithoutOverlapping()
s.Command("emails:send").Weekdays().At("08:00").OnOneServer()
```

The core needs only the cron expression parser [robfig/cron](https://github.com/robfig/cron). It works with [perago](integrations.md#perago) (queued jobs and a shared cache) and [migro](integrations.md#migro) (locks in your database) through optional modules, and never requires them.

| Page | What it covers |
|---|---|
| [Getting started](getting-started.md) | Install, define tasks, run the scheduler |
| [Frequencies](frequencies.md) | Every frequency method and the cron expression it sets |
| [Constraints and locks](constraints-and-locks.md) | `When`, `Between`, timezones, `WithoutOverlapping`, `OnOneServer`, background tasks, maintenance and pause |
| [Hooks, output and events](hooks-and-events.md) | Before/after hooks, pings, output files and email, events |
| [The command line](command-line.md) | `schedule:run`, `work`, `list`, `test`, `interrupt`, `clear-cache`, `pause`, `continue` |
| [perago and migro](integrations.md) | The optional integration modules |
| [Errors](errors.md) | Error codes |
| [Testing](testing.md) | Fake clock and in-process runs |
| [Coming from Laravel](coming-from-laravel.md) | Laravel code and its vigilo equivalent |
