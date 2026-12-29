package recall

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no clock and no zone. A recall list is dated by
// the day it was issued and a medicine by the day a batch expires; the hour
// never matters and a zone would only introduce a bug. The zero Date is "no
// date given", which is a real and common state — many list rows carry no
// issue date — and is kept distinct from any real day.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// Today is the current local day. It is read at the moment it is asked for, so a
// page left open overnight does not keep yesterday's date.
func Today() Date { return fromTime(time.Now()) }

func fromTime(t time.Time) Date {
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// NewDate builds a day, used by tests and by code that computes one.
func NewDate(y int, m time.Month, d int) Date { return Date{Year: y, Month: m, Day: d} }

// Zero reports the "no date given" state.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

func (d Date) time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Before reports whether d falls strictly before other. The zero date is never
// before or after a real one; callers test Zero first.
func (d Date) Before(other Date) bool { return d.time().Before(other.time()) }

// DaysSince returns how many whole days have passed from d up to asOf. It is
// used to judge whether the newest list is stale.
func (d Date) DaysSince(asOf Date) int {
	return int(asOf.time().Sub(d.time()).Hours() / 24)
}

// MarshalJSON writes a date as an ISO "yyyy-mm-dd" string, or "" for the zero
// date. The struct used to marshal as an object, which the web interface rendered
// as "[object Object]" everywhere a date was shown; a string shows as the date.
func (d Date) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

// UnmarshalJSON reads the ISO-string form, and also the older {year,month,day}
// object form so a data file or backup written before this change still loads.
func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		parsed, perr := ParseDate(s)
		if perr != nil {
			return perr
		}
		*d = parsed
		return nil
	}
	var obj struct {
		Year  int        `json:"year"`
		Month time.Month `json:"month"`
		Day   int        `json:"day"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	*d = Date{Year: obj.Year, Month: obj.Month, Day: obj.Day}
	return nil
}

// ParseDate reads an ISO yyyy-mm-dd date, the form every date input sends. An
// empty string is the zero date, not an error.
func ParseDate(s string) (Date, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Date{}, nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date (use yyyy-mm-dd)", s)
	}
	return fromTime(t), nil
}
