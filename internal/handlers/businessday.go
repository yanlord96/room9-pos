package handlers

import "time"

// Business day: Room 9 opens 14:00 and closes 06:00, so a "day" in reports runs from
// 06:00 WIB to 06:00 the next morning. Anything paid before 06:00 belongs to the
// previous day (the night that shift opened). Month boundaries follow the same rule,
// so the whole last night of a month counts toward that month.
//
// In SQL every date grouping uses strftime(..., <col>, 'localtime', '-6 hours'); the
// container runs with TZ=Asia/Jakarta. Keep that offset in step with this constant
// (and with businessNow() in web/src/lib/utils.ts).
const businessDayStartHour = 6

// businessNow is the current time shifted back to its business day: its date is the
// business date right now.
func businessNow() time.Time {
	return time.Now().In(wib).Add(-businessDayStartHour * time.Hour)
}

// businessDayStart is when the business day dated `day` (YYYY-MM-DD) begins.
func businessDayStart(day string) (time.Time, error) {
	d, err := time.ParseInLocation("2006-01-02", day, wib)
	if err != nil {
		return d, err
	}
	return d.Add(businessDayStartHour * time.Hour), nil
}
