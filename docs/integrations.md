---
title: perago and migro
nav_order: 7
description: "The optional integration modules."
---

# perago and migro

vigilo never imports either library. Each integration is a separate module, so a project downloads only what it uses.

## perago

[perago](https://github.com/LouisRiverstone/perago) is Laravel's queues for Go. The `vigilo/perago` module lets the scheduler queue perago jobs and lock through perago's cache.

```
go get github.com/LouisRiverstone/vigilo/perago@latest
```

```go
import vigiloperago "github.com/LouisRiverstone/vigilo/perago"

s, _ := vigilo.New(vigiloperago.Wire(manager, vigilo.Config{}))
s.Job(&PruneSessions{}, "maintenance", "").Daily() // perago dispatches it
```

`Wire` fills the `Cache`, `Dispatcher`, `Logger` and `Now` that `cfg` leaves empty, from the `*perago.Manager`. A `Cache` you set yourself stays. perago's cache (the database, or Redis through `perago/redis`) is what makes `OnOneServer` and `WithoutOverlapping` hold across servers. `Dispatcher` alone is `vigiloperago.Dispatcher{Manager: m}`; the job must be a `perago.Job`, else `JOB_DISPATCH_FAILED`.

Maintenance follows perago too: `Wire` sets `Config.Maintenance` from perago's `Config.Maintenance`, so tasks pause while the queues do. Ready-made maintenance tasks, each returning the `*Event` to chain a frequency on:

```go
vigiloperago.PruneFailed(s, manager, 48*time.Hour).Daily().OnOneServer()
vigiloperago.PruneBatches(s, manager, 24*time.Hour, 0, 0).Daily().OnOneServer()
vigiloperago.MonitorQueues(s, manager, 1000, "redis:default").EveryMinute()
```

vigilo's `Cache` has the same methods as perago's, minus `Increment`, which is why perago's caches satisfy it as they are.

## migro

[migro](https://github.com/LouisRiverstone/migro) is models and migrations for Go. The `vigilo/migro` module keeps the locks in your database, so `OnOneServer` works across servers with no Redis.

```
go get github.com/LouisRiverstone/vigilo/migro@latest
```

```go
import vigilomigro "github.com/LouisRiverstone/vigilo/migro"

db, _ := migro.Open(migro.Config{Dialect: "postgres", DSN: dsn})
cache, _ := vigilomigro.Cache(db, "") // "" is the default table, "cache"
s, _ := vigilo.New(vigilo.Config{Cache: cache})
```

Create the table with a migro migration:

```go
func (CreateCacheTable) Up(ctx context.Context, s *schema.Builder) error {
	return vigilomigro.CreateCacheTable(ctx, s, "")
}
```

The table is perago's `cache` table (`key`, `value`, `expiration`): an app that runs perago and vigilo shares it. The cache is atomic on every migro dialect (PostgreSQL, CockroachDB, MySQL, MariaDB, SQLite, SQL Server, Oracle). This module reuses perago's database cache, so it requires perago too; the core still does not.

Two more tasks use migro's models and migrations:

```go
vigilomigro.PruneModels(s, db).Daily().OnOneServer()                // model:prune
vigilomigro.PendingMigrations(s, migrator, alert).EveryFiveMinutes() // alert(ctx, names) when migrations are unapplied
```

### One database, several services

perago and vigilo share the `cache` table. Services that share one database set a different `Config.Namespace` each, so a task name used in two services does not collide and pausing one does not pause the others. Replicas of one service share the same value.

## Without either

Any type with `Get`, `Put`, `Add`, `Forget` and `ForgetIf` is a `vigilo.Cache`, so Redis, Memcached or a table of your own work as well. `Add` must be atomic: it is what holds the locks.
