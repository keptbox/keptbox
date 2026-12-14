package drive

import (
	"testing"
	"time"
)

func TestTakenFromName(t *testing.T) {
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	at := func(y, mo, d, h, mi, s int) time.Time { return time.Date(y, time.Month(mo), d, h, mi, s, 0, time.UTC) }
	found := []struct {
		name string
		want time.Time
	}{
		{"IMG_20240115_123456.jpg", at(2024, 1, 15, 12, 34, 56)},
		{"VID_20231231_235959.mp4", at(2023, 12, 31, 23, 59, 59)},
		{"PXL_20240115_123456789.jpg", at(2024, 1, 15, 12, 34, 56)},
		{"IMG-20240115-WA0001.jpg", at(2024, 1, 15, 12, 0, 0)},
		{"VID-20240115-WA0001.mp4", at(2024, 1, 15, 12, 0, 0)},
		{"WhatsApp Image 2024-01-15 at 12.34.56.jpeg", at(2024, 1, 15, 12, 34, 56)},
		{"Screenshot_20240115-123456.png", at(2024, 1, 15, 12, 34, 56)},
		{"Screenshot_2024-01-15-12-34-56.png", at(2024, 1, 15, 12, 34, 56)},
		{"Screenshot 2024-01-15 at 12.34.56.png", at(2024, 1, 15, 12, 34, 56)},
		{"signal-2024-01-15-123456.jpg", at(2024, 1, 15, 12, 34, 56)},
		{"20240115_123456.jpg", at(2024, 1, 15, 12, 34, 56)},
		{"2024-01-15.jpg", at(2024, 1, 15, 12, 0, 0)},
		{"holiday 2019.07.04.jpg", at(2019, 7, 4, 12, 0, 0)},
		{"FB_IMG_1700000000000.jpg", time.UnixMilli(1700000000000).UTC()},
		{"signal-1700000000000.jpg", time.UnixMilli(1700000000000).UTC()},
	}
	for _, c := range found {
		got, ok := takenFromName(c.name, now)
		if !ok || !got.Equal(c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, got, ok, c.want)
		}
	}
	for _, name := range []string{
		"photo.jpg",
		"IMG_0001.jpg",
		"DSC01234.jpg",
		"20241399.jpg",                // no such month
		"2024-02-31.jpg",              // no such day
		"2099-01-15.jpg",              // not yet
		"1850-01-15.jpg",              // not a year of ours
		"2026-11-12 tomorrow.jpg",     // days ahead
		"12345678.jpg",                // a number
		"202401151.jpg",               // a longer number that begins like a date
		"2024-0115.jpg",               // mixed
		"abc20240115999999999999.jpg", // a date followed by a long number
		"1794168833.jpg",              // seconds, not a date
		"q1794168833_80.jpg",
		"9999999999999.jpg",
		"",
	} {
		if got, ok := takenFromName(name, now); ok {
			t.Errorf("%q was taken for %v", name, got)
		}
	}
}
