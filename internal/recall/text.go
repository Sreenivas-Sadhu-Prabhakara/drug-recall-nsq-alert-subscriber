// Package recall is the whole brain of the Drug Recall & NSQ Alert Subscriber.
//
// A pharmacy records the medicines it actually stocks — by molecule, brand,
// maker and the batch numbers on the shelf. It then imports the recall and
// not-of-standard-quality (NSQ) lists that regulators publish: the CDSCO
// monthly NSQ / spurious lists in India, the FDA recall advisories in the
// Philippines. This package matches the lists against the stock and says which
// of the pharmacy's own medicines a list names, and how certain that match is.
//
// Nothing in here reaches the network and nothing is seeded from memory. The
// recall data is the operator's to import from the official source; a medicine
// this tool has never been told about simply cannot be reported, and the tool
// says so plainly rather than returning a reassuring "nothing recalled".
package recall

import "strings"

// Norm folds a name or a batch number to the form used for matching: lower
// case, with every character that is not a letter or a digit removed. It exists
// because the same thing is written many ways — "Para-cetamol", "paracetamol",
// "PARACETAMOL" and "Para cetamol" are one molecule, and a batch printed "A-23"
// on the carton is keyed "A 23" in a list. Matching the raw strings would miss
// all of those and report the recalled stock as clean, which is the one failure
// this tool must never make.
func Norm(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// contained reports whether the two normalised names refer to the same thing by
// one containing the other. CDSCO prints a maker as the full legal name plus its
// factory address ("Himalaya Meditek Pvt Ltd, Plot No.35..."), while a pharmacy
// records "Himalaya Meditek"; a product is printed "Brand (Molecule)". Plain
// equality would miss both. Containment is only trusted when the shorter string
// is long enough to be a real name and not an accident — a four-character
// fragment inside a longer word is not a match.
const minContainLen = 4

func contained(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	short, long := a, b
	if len(short) > len(long) {
		short, long = long, short
	}
	if len(short) < minContainLen {
		return false
	}
	return strings.Contains(long, short)
}

// Same reports whether two names match: the normalised strings are equal, or one
// contains the other under the rule above. Empty strings never match, because an
// unrecorded field is not agreement.
func Same(a, b string) bool {
	na, nb := Norm(a), Norm(b)
	return na != "" && nb != "" && contained(na, nb)
}

// Near reports whether two names are a look-alike: not the same under Same, but
// within a small edit distance once normalised. It is how the tool surfaces
// "Amoxicillin" beside "Amoxycillin" and "Glenmark" beside "Glanmark" instead of
// silently treating them as two unrelated things and reporting no clash. Near is
// only meaningful for names of a real length; a one-letter string is near
// everything.
func Near(a, b string) bool {
	na, nb := Norm(a), Norm(b)
	if na == "" || nb == "" || contained(na, nb) {
		return false
	}
	shortest := len(na)
	if len(nb) < shortest {
		shortest = len(nb)
	}
	if shortest < minContainLen {
		return false
	}
	// A longer name tolerates a second typo; a short one only a single edit,
	// so "aspirin"/"asprin" is near but "cipla"/"cadila" is not.
	limit := 1
	if shortest >= 8 {
		limit = 2
	}
	return levenshtein(na, nb) <= limit
}

// levenshtein is the ordinary edit distance, two rows rather than a full matrix
// because the strings are short names.
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = min3(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}
