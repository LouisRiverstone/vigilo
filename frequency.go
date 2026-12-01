package vigilo

import (
	"strconv"
	"strings"
	"time"
)

// clock is a time of day.
type clock struct{ hour, minute, second int }

func (c clock) seconds() int { return c.hour*3600 + c.minute*60 + c.second }

// parseClock reads "15", "15:04" or "15:04:05".
func parseClock(v string) (clock, *Error) {
	parts := strings.Split(strings.TrimSpace(v), ":")
	if len(parts) > 3 {
		return clock{}, Newf(InvalidTime, "%q is not a time of day", v)
	}
	var n [3]int
	limits := [3]int{23, 59, 59}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || x > limits[i] {
			return clock{}, Newf(InvalidTime, "%q is not a time of day", v)
		}
		n[i] = x
	}
	return clock{n[0], n[1], n[2]}, nil
}

func (e *Event) clockFields(v string) (clock, bool) {
	c, err := parseClock(v)
	if err != nil {
		e.fail(err)
		return clock{}, false
	}
	return c, true
}

func (e *Event) minutes(minutes []int) (string, bool) {
	if len(minutes) == 0 {
		return "0", true
	}
	parts := make([]string, len(minutes))
	for i, m := range minutes {
		if m < 0 || m > 59 {
			e.fail(Newf(InvalidTime, "minute %d is outside 0-59", m))
			return "", false
		}
		parts[i] = strconv.Itoa(m)
	}
	return strings.Join(parts, ","), true
}

func (e *Event) hourly(step string, minutes []int) *Event {
	m, ok := e.minutes(minutes)
	if !ok {
		return e
	}
	return e.splice(0, m).splice(1, step)
}

func (e *Event) every(repeat int) *Event { e.repeat = repeat; return e }

// Sub-minute frequencies run inside the minute `schedule:run` is called, so Run stays alive
// until the minute ends. Prefer dispatching a job or RunInBackground for them.
func (e *Event) EverySecond() *Event         { return e.every(1) }
func (e *Event) EveryTwoSeconds() *Event     { return e.every(2) }
func (e *Event) EveryFiveSeconds() *Event    { return e.every(5) }
func (e *Event) EveryTenSeconds() *Event     { return e.every(10) }
func (e *Event) EveryFifteenSeconds() *Event { return e.every(15) }
func (e *Event) EveryTwentySeconds() *Event  { return e.every(20) }
func (e *Event) EveryThirtySeconds() *Event  { return e.every(30) }

func (e *Event) EveryMinute() *Event         { return e.splice(0, "*") }
func (e *Event) EveryTwoMinutes() *Event     { return e.splice(0, "*/2") }
func (e *Event) EveryThreeMinutes() *Event   { return e.splice(0, "*/3") }
func (e *Event) EveryFourMinutes() *Event    { return e.splice(0, "*/4") }
func (e *Event) EveryFiveMinutes() *Event    { return e.splice(0, "*/5") }
func (e *Event) EveryTenMinutes() *Event     { return e.splice(0, "*/10") }
func (e *Event) EveryFifteenMinutes() *Event { return e.splice(0, "*/15") }
func (e *Event) EveryThirtyMinutes() *Event  { return e.splice(0, "0,30") }

// Hourly runs at minute 0 of every hour.
func (e *Event) Hourly() *Event { return e.splice(0, "0") }

// HourlyAt runs every hour at the given minutes past the hour.
func (e *Event) HourlyAt(minutes ...int) *Event {
	m, ok := e.minutes(minutes)
	if !ok {
		return e
	}
	return e.splice(0, m)
}

// EveryOddHour runs at the 1st, 3rd ... hours, at the given minute (default 0).
func (e *Event) EveryOddHour(minute ...int) *Event    { return e.hourly("1-23/2", minute) }
func (e *Event) EveryTwoHours(minute ...int) *Event   { return e.hourly("*/2", minute) }
func (e *Event) EveryThreeHours(minute ...int) *Event { return e.hourly("*/3", minute) }
func (e *Event) EveryFourHours(minute ...int) *Event  { return e.hourly("*/4", minute) }
func (e *Event) EverySixHours(minute ...int) *Event   { return e.hourly("*/6", minute) }

// Daily runs at midnight.
func (e *Event) Daily() *Event { return e.splice(0, "0").splice(1, "0") }

// DailyAt runs every day at "15:04" (or just "15").
func (e *Event) DailyAt(at string) *Event {
	c, ok := e.clockFields(at)
	if !ok {
		return e
	}
	return e.splice(0, strconv.Itoa(c.minute)).splice(1, strconv.Itoa(c.hour))
}

// At is DailyAt, for chaining after a day constraint: Weekdays().At("08:00").
func (e *Event) At(at string) *Event { return e.DailyAt(at) }

// TwiceDaily runs at the two hours, on the hour.
func (e *Event) TwiceDaily(first, second int) *Event { return e.TwiceDailyAt(first, second, 0) }

// TwiceDailyAt runs at the two hours, at minute offset.
func (e *Event) TwiceDailyAt(first, second, offset int) *Event {
	if first < 0 || first > 23 || second < 0 || second > 23 {
		e.fail(Newf(InvalidTime, "hours %d and %d must be within 0-23", first, second))
		return e
	}
	m, ok := e.minutes([]int{offset})
	if !ok {
		return e
	}
	return e.splice(0, m).splice(1, strconv.Itoa(first)+","+strconv.Itoa(second))
}

// DaysOfMonth runs on the given days of the month.
func (e *Event) DaysOfMonth(days ...int) *Event {
	parts := make([]string, len(days))
	for i, d := range days {
		if d < 1 || d > 31 {
			e.fail(Newf(InvalidTime, "day of month %d is outside 1-31", d))
			return e
		}
		parts[i] = strconv.Itoa(d)
	}
	return e.splice(2, strings.Join(parts, ","))
}

// Weekdays limits the task to Monday through Friday.
func (e *Event) Weekdays() *Event { return e.splice(4, "1-5") }

// Weekends limits the task to Saturday and Sunday.
func (e *Event) Weekends() *Event { return e.splice(4, "0,6") }

func (e *Event) Mondays() *Event    { return e.Days(time.Monday) }
func (e *Event) Tuesdays() *Event   { return e.Days(time.Tuesday) }
func (e *Event) Wednesdays() *Event { return e.Days(time.Wednesday) }
func (e *Event) Thursdays() *Event  { return e.Days(time.Thursday) }
func (e *Event) Fridays() *Event    { return e.Days(time.Friday) }
func (e *Event) Saturdays() *Event  { return e.Days(time.Saturday) }
func (e *Event) Sundays() *Event    { return e.Days(time.Sunday) }

// Days limits the task to the given days of the week.
func (e *Event) Days(days ...time.Weekday) *Event {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = strconv.Itoa(int(d))
	}
	return e.splice(4, strings.Join(parts, ","))
}

// Weekly runs on Sunday at midnight.
func (e *Event) Weekly() *Event { return e.Daily().splice(4, "0") }

// WeeklyOn runs on a day of the week at "15:04".
func (e *Event) WeeklyOn(day time.Weekday, at string) *Event { return e.DailyAt(at).Days(day) }

// Monthly runs on the 1st at midnight.
func (e *Event) Monthly() *Event { return e.Daily().splice(2, "1") }

// MonthlyOn runs on a day of the month at "15:04".
func (e *Event) MonthlyOn(day int, at string) *Event { return e.DailyAt(at).DaysOfMonth(day) }

// TwiceMonthly runs on two days of the month at "15:04".
func (e *Event) TwiceMonthly(first, second int, at string) *Event {
	return e.DailyAt(at).DaysOfMonth(first, second)
}

// LastDayOfMonth runs on the month's last day at "15:04".
func (e *Event) LastDayOfMonth(at string) *Event {
	e.DailyAt(at)
	e.filters = append(e.filters, func(t time.Time) bool {
		l := t.In(e.location())
		return l.AddDate(0, 0, 1).Month() != l.Month()
	})
	return e
}

// Quarterly runs on the first day of every quarter at midnight.
func (e *Event) Quarterly() *Event { return e.Daily().splice(2, "1").splice(3, "1-12/3") }

// QuarterlyOn runs on a day of every quarter at "15:04".
func (e *Event) QuarterlyOn(day int, at string) *Event {
	return e.DailyAt(at).DaysOfMonth(day).splice(3, "1-12/3")
}

// Yearly runs on January 1st at midnight.
func (e *Event) Yearly() *Event { return e.Daily().splice(2, "1").splice(3, "1") }

// YearlyOn runs on a month and day at "15:04".
func (e *Event) YearlyOn(month time.Month, day int, at string) *Event {
	return e.DailyAt(at).DaysOfMonth(day).splice(3, strconv.Itoa(int(month)))
}
