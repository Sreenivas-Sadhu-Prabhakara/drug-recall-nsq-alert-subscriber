package recall

import (
	"fmt"
	"strings"
)

// ParseCount reads a count of units — strips, vials, boxes on hand or
// quarantined. It is deliberately strict about commas: a bare "1000", the
// Indian grouping "1,00,000" and the international grouping "100,000" are all
// accepted and mean the same number, but "1,5", "80,50" and "1,00,00" are
// refused with a message that quotes what was typed. A tool that quietly turned
// "1,5" into 15 would quarantine or release the wrong quantity. Counts are whole
// units, so no decimal part is accepted.
//
// Every number the tool itself writes into a form (a pre-fill, an edit) is a
// plain run of digits, so it reads back through this parser unchanged.
func ParseCount(s string) (int, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, nil
	}
	digits, err := parseGrouped(raw)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range digits {
		n = n*10 + int(r-'0')
		if n > 1_000_000_000 {
			return 0, fmt.Errorf("%q is a larger count than this tool will hold", raw)
		}
	}
	return n, nil
}

// parseGrouped validates thousands separators and returns the bare digits.
func parseGrouped(raw string) (string, error) {
	if strings.ContainsAny(raw, ".") {
		return "", fmt.Errorf("%q is not a whole number of units", raw)
	}
	if !strings.Contains(raw, ",") {
		if !allDigits(raw) {
			return "", fmt.Errorf("%q is not a number", raw)
		}
		return raw, nil
	}
	groups := strings.Split(raw, ",")
	for _, g := range groups {
		if !allDigits(g) || g == "" {
			return "", fmt.Errorf("%q is not a number grouped with commas", raw)
		}
	}
	head, tail := groups[0], groups[1:]
	// The last group must be exactly three digits in both the Indian and the
	// international systems.
	for i, g := range tail {
		if len(g) != 3 {
			// Allow only the very common 2-digit lead groups of Indian
			// grouping (1,00,000) for the groups before the final triple.
			if i < len(tail)-1 && len(g) == 2 {
				continue
			}
			return "", fmt.Errorf("%q has a misplaced comma group", raw)
		}
	}
	if len(head) < 1 || len(head) > 3 {
		return "", fmt.Errorf("%q has a misplaced comma group", raw)
	}
	return strings.Join(groups, ""), nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
