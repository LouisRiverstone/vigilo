# Changelog

All notable changes to this project are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] - 2026-12-01

### Added

- `vigilo/perago`: `Wire` sets `Config.Maintenance` from perago; `PruneFailed`, `PruneBatches` and `MonitorQueues` schedule perago's maintenance.
- `vigilo/migro`: `PruneModels` and `PendingMigrations`.
- Docs: sharing one database between services with `Config.Namespace`.

## [0.1.0] - 2026-12-01

First release.

### Added

- `Config.Namespace` prefixes every cache key (locks, pause, interrupt), so services sharing one cache or database keep their schedules apart.
- Tasks: `Call`, `Command` (in-process through `CommandRunner`, or as a subprocess), `Exec`, `Shell` and `Job`, with `Group` and `AlwaysOnOneServer`.
- Every frequency of Laravel's scheduler: minutes, hours, daily, weekly, monthly, quarterly, yearly, days of the week and month, `LastDayOfMonth`, `Cron`, and sub-minute tasks (`EverySecond` … `EveryThirtySeconds`).
- Constraints: `When`, `Skip`, `Between`, `UnlessBetween`, `Environments`, `Timezone`, maintenance mode and pause.
- `WithoutOverlapping`, `OnOneServer`, `RunInBackground`, `UseCache`, `EvenInMaintenanceMode`, `EvenWhenPaused`.
- Output: `SendOutputTo`, `AppendOutputTo`, `EmailOutputTo`, `EmailOutputOnFailure`.
- Hooks `Before`, `After`, `OnSuccess`, `OnFailure`, pings (`PingBefore`, `ThenPing`, `PingOnSuccess`, `PingOnFailure` and their `If` variants) and the events `TaskStarting`, `TaskFinished`, `TaskBackgroundFinished`, `TaskSkipped`, `TaskFailed`.
- `Run`, `Work`, `Test`, `List`, `Pause`, `Resume`, `Interrupt`, `ClearLocks`, and the `console` package with every `schedule:*` command.
- Modules: `perago` (queued jobs and shared cache) and `migro` (database cache and migration).

[Unreleased]: https://github.com/LouisRiverstone/vigilo/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/LouisRiverstone/vigilo/releases/tag/v0.1.0
