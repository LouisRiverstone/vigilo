---
title: Frequencies
nav_order: 3
description: "Every frequency method and the cron expression it sets."
---

# Frequencies

A task starts as `* * * * *` (every minute). Frequency methods replace some of the five cron fields and leave the others, exactly as Laravel's do, so `Weekdays().At("08:00")` and `At("08:00").Weekdays()` are the same task. `Cron` replaces all five.

<details open markdown="block">
  <summary>Table of contents</summary>
  {: .text-delta }
1. TOC
{:toc}
</details>

## Minutes and seconds

| Method | Expression |
|---|---|
| `Cron("*/5 8-17 * * 1-5")` | as written (five fields: minute hour day-of-month month day-of-week) |
| `EveryMinute()` | `* * * * *` |
| `EveryTwoMinutes()` … `EveryFiveMinutes()` | `*/2`, `*/3`, `*/4`, `*/5` in the minute field |
| `EveryTenMinutes()`, `EveryFifteenMinutes()` | `*/10`, `*/15` |
| `EveryThirtyMinutes()` | `0,30 * * * *` |
| `EverySecond()`, `EveryTwoSeconds()`, `EveryFiveSeconds()`, `EveryTenSeconds()`, `EveryFifteenSeconds()`, `EveryTwentySeconds()`, `EveryThirtySeconds()` | the expression is unchanged; the task repeats inside each minute it is due |

## Hours

| Method | Expression |
|---|---|
| `Hourly()` | `0 * * * *` |
| `HourlyAt(17)` | `17 * * * *`; several minutes are allowed: `HourlyAt(5, 35)` |
| `EveryOddHour(m...)` | `m 1-23/2 * * *` |
| `EveryTwoHours(m...)`, `EveryThreeHours`, `EveryFourHours`, `EverySixHours` | `m */2 * * *` … `*/6`; the minute `m` defaults to 0 |

## Days

| Method | Expression |
|---|---|
| `Daily()` | `0 0 * * *` |
| `DailyAt("13:00")`, `At("13:00")` | `0 13 * * *` |
| `TwiceDaily(1, 13)` | `0 1,13 * * *` |
| `TwiceDailyAt(1, 13, 15)` | `15 1,13 * * *` |
| `Weekdays()`, `Weekends()` | day-of-week `1-5`, `0,6` |
| `Mondays()` … `Sundays()` | one day of the week |
| `Days(time.Sunday, time.Wednesday)` | day-of-week `0,3` |
| `DaysOfMonth(1, 10, 20)` | day-of-month `1,10,20` |

## Weeks, months and years

| Method | Expression |
|---|---|
| `Weekly()` | `0 0 * * 0` (Sunday midnight) |
| `WeeklyOn(time.Monday, "8:00")` | `0 8 * * 1` |
| `Monthly()` | `0 0 1 * *` |
| `MonthlyOn(4, "15:00")` | `0 15 4 * *` |
| `TwiceMonthly(1, 16, "13:00")` | `0 13 1,16 * *` |
| `LastDayOfMonth("15:00")` | `0 15 * * *`, plus a filter that passes only on the month's last day |
| `Quarterly()` | `0 0 1 1-12/3 *` |
| `QuarterlyOn(4, "14:00")` | `0 14 4 1-12/3 *` |
| `Yearly()` | `0 0 1 1 *` |
| `YearlyOn(time.June, 1, "17:00")` | `0 17 1 6 *` |

Times are `"15"`, `"15:04"` or `"15:04:05"` (seconds only matter to `Between`). An invalid time or minute is reported by `Validate` as `INVALID_TIME`.

{: .note }
robfig/cron's day-of-week field takes `0`-`6`; `7` for Sunday is not accepted. When both day-of-month and day-of-week are restricted, a task runs when either matches, as in Vixie cron and Laravel.
