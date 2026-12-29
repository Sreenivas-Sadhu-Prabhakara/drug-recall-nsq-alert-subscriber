package recall

import "testing"

func TestParseCountGroupings(t *testing.T) {
	ok := map[string]int{
		"":          0,
		"1000":      1000,
		"1,000":     1000,
		"100,000":   100000, // international grouping
		"1,00,000":  100000, // Indian grouping
		"12,34,567": 1234567,
		"50":        50,
	}
	for in, want := range ok {
		got, err := ParseCount(in)
		if err != nil {
			t.Errorf("ParseCount(%q) errored: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseCount(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseCountRejectsMalformed(t *testing.T) {
	// The trap: "1,5" must not become 15, "80,50" must not become 8050.
	for _, in := range []string{"1,5", "80,50", "1,00,00", "1.5", "abc", "1,,000", "10,0000"} {
		if n, err := ParseCount(in); err == nil {
			t.Errorf("ParseCount(%q) = %d, want error", in, n)
		}
	}
}

func TestParseCountRoundTripsToolOwnOutput(t *testing.T) {
	// Values the tool writes into a form are plain digits and must read back.
	for _, n := range []int{0, 7, 1000, 100000} {
		s := itoaPlain(n)
		got, err := ParseCount(s)
		if err != nil || got != n {
			t.Errorf("round trip of %d via %q = %d, %v", n, s, got, err)
		}
	}
}

func itoaPlain(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
