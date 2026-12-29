package recall

import (
	"encoding/json"
	"testing"
	"time"
)

// A date must serialise as an ISO string, not an object: the web interface shows
// whatever JSON holds, and an object rendered as "[object Object]" everywhere a
// date appeared — the issue date of a list, the day a batch was quarantined.
func TestDateMarshalsAsISOString(t *testing.T) {
	b, err := json.Marshal(NewDate(2025, time.May, 15))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `"2025-05-15"` {
		t.Errorf("a date should marshal as an ISO string, got %s", b)
	}
	b, _ = json.Marshal(Date{}) // the zero date
	if string(b) != `""` {
		t.Errorf("the zero date should marshal as an empty string, got %s", b)
	}
}

func TestDateUnmarshalsStringAndLegacyObject(t *testing.T) {
	var d Date
	if err := json.Unmarshal([]byte(`"2025-05-15"`), &d); err != nil {
		t.Fatal(err)
	}
	if d != NewDate(2025, time.May, 15) {
		t.Errorf("string form did not round-trip, got %+v", d)
	}
	var z Date
	if err := json.Unmarshal([]byte(`""`), &z); err != nil || !z.Zero() {
		t.Errorf("empty string should be the zero date, got %+v err=%v", z, err)
	}
	// A file written before the string form stored the object; it must still load.
	var legacy Date
	if err := json.Unmarshal([]byte(`{"year":2025,"month":5,"day":15}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy != NewDate(2025, time.May, 15) {
		t.Errorf("legacy object form did not load, got %+v", legacy)
	}
}
