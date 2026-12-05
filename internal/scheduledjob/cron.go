package scheduledjob

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

var standardCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// ParseSchedule validates a 5-field standard cron expression and IANA timezone.
func ParseSchedule(cronExpr, timezone string) (cron.Schedule, *time.Location, error) {
	expr := strings.TrimSpace(cronExpr)
	if expr == "" {
		return nil, nil, fmt.Errorf("cron expression is required")
	}
	if strings.HasPrefix(expr, "@") {
		return nil, nil, fmt.Errorf("cron expression must use standard 5-field format")
	}
	schedule, err := standardCronParser.Parse(expr)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid cron expression: %w", err)
	}
	tz := strings.TrimSpace(timezone)
	if tz == "" {
		tz = "UTC"
	}
	if strings.EqualFold(tz, "Local") {
		return nil, nil, fmt.Errorf("invalid timezone %q: Local is not allowed", tz)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
	}
	return schedule, loc, nil
}

// NextRunAt computes the next scheduled execution time in UTC strictly after `after`.
func NextRunAt(cronExpr, timezone string, after time.Time) (time.Time, error) {
	schedule, loc, err := ParseSchedule(cronExpr, timezone)
	if err != nil {
		return time.Time{}, err
	}
	next := schedule.Next(after.In(loc))
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron expression has no future run time")
	}
	return next.UTC(), nil
}

// PreviewNextRuns returns the next `count` scheduled run timestamps in UTC.
func PreviewNextRuns(cronExpr, timezone string, after time.Time, count int) ([]time.Time, error) {
	if count <= 0 {
		return nil, nil
	}
	schedule, loc, err := ParseSchedule(cronExpr, timezone)
	if err != nil {
		return nil, err
	}
	runs := make([]time.Time, 0, count)
	cursor := after.In(loc)
	for i := 0; i < count; i++ {
		next := schedule.Next(cursor)
		if next.IsZero() {
			break
		}
		runs = append(runs, next.UTC())
		cursor = next
	}
	return runs, nil
}
