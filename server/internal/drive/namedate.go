package drive

import (
	"regexp"
	"strconv"
	"time"
)

// A date in a file's name: phones and apps put one there, and it is often all there is. WhatsApp strips
// the EXIF from a photo and keeps IMG-20240115-WA0001.jpg, a screenshot never had any.
var (
	// 2024-01-15 or 20240115, then perhaps a time, in the many ways names are written:
	// IMG_20240115_123456, PXL_20240115_123456789, Screenshot_2024-01-15-12-34-56,
	// signal-2024-01-15-123456, WhatsApp Image 2024-01-15 at 12.34.56.
	dateInName = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)[0-9]{2})([-_.]?)(0[1-9]|1[0-2])([-_.]?)(0[1-9]|[12][0-9]|3[01])(?:[-_. ]*(?:at[-_. ]*)?([01][0-9]|2[0-3])[-_.:h]?([0-5][0-9])[-_.:m]?([0-5][0-9])?)?([0-9]*)`)
	// The milliseconds since 1970 that some apps name files with: FB_IMG_1700000000000.jpg.
	millisInName = regexp.MustCompile(`(?:^|[^0-9])(1[3-9][0-9]{11})(?:[^0-9]|$)`)
)

// takenFromName reads the date in a name. It answers false rather than guess: a number that only looks
// like a date is left alone, and a date in the future or before digital photos is not believed. The
// result is the clock in the name as if it were UTC, as EXIF's is here.
func takenFromName(name string, now time.Time) (time.Time, bool) {
	if m := dateInName.FindStringSubmatch(name); m != nil {
		// Written with one way of separating: 2024-0115 is not a date anyone writes.
		if m[2] == m[4] && (m[6] != "" || m[9] == "") {
			year, _ := strconv.Atoi(m[1])
			month, _ := strconv.Atoi(m[3])
			day, _ := strconv.Atoi(m[5])
			hour, minute, second := 12, 0, 0 // a date alone: the middle of it stays that day everywhere
			if m[6] != "" {
				hour, _ = strconv.Atoi(m[6])
				minute, _ = strconv.Atoi(m[7])
				if m[8] != "" {
					second, _ = strconv.Atoi(m[8])
				}
			}
			when := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
			// time.Date moves 31 February to March: that is not what the name says.
			if when.Day() == day && believable(when, now) {
				return when, true
			}
		}
	}
	if m := millisInName.FindStringSubmatch(name); m != nil {
		ms, err := strconv.ParseInt(m[1], 10, 64)
		if when := time.UnixMilli(ms).UTC(); err == nil && believable(when, now) {
			return when, true
		}
	}
	return time.Time{}, false
}

func believable(when, now time.Time) bool {
	return when.Year() >= 1990 && !when.After(now.Add(48*time.Hour))
}
