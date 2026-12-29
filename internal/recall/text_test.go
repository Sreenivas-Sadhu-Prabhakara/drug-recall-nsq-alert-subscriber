package recall

import "testing"

func TestNormFoldsSpacingPunctuationAndCase(t *testing.T) {
	cases := [][2]string{
		{"Para-cetamol", "paracetamol"},
		{"PARA CETAMOL", "paracetamol"},
		{"A-23", "a23"},
		{"A 23", "a23"},
		{"  Amoxicillin 500mg  ", "amoxicillin500mg"},
	}
	for _, c := range cases {
		if got := Norm(c[0]); got != c[1] {
			t.Errorf("Norm(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestSameMatchesVariantsAndContainment(t *testing.T) {
	// The same thing written two ways must match, or recalled stock reads clean.
	if !Same("Para-cetamol", "paracetamol") {
		t.Error("spelling/punctuation variants should match")
	}
	// A maker recorded short vs the list's full legal name plus address.
	if !Same("Himalaya Meditek", "Himalaya Meditek Pvt Ltd, Plot No.35 & 36, Pharmacity, Selaqui") {
		t.Error("a recorded maker should match the list's fuller maker string")
	}
	// A product name carried inside "Brand (Molecule)".
	if !Same("Calpol", "Calpol (Paracetamol)") {
		t.Error("brand should match 'brand (molecule)'")
	}
	// Short fragments must not match by accident.
	if Same("cal", "calpol") {
		t.Error("a 3-letter fragment must not match a longer word")
	}
	if Same("", "anything") {
		t.Error("an empty name is never agreement")
	}
}

func TestNearFlagsLookalikesButNotDistinctNames(t *testing.T) {
	if !Near("Amoxicillin", "Amoxycillin") {
		t.Error("Amoxicillin/Amoxycillin should be a look-alike")
	}
	if !Near("aspirin", "asprin") {
		t.Error("aspirin/asprin should be a look-alike")
	}
	if Near("Cipla", "Cadila") {
		t.Error("two distinct makers must not be called look-alikes")
	}
	if Near("Calpol", "Calpol (Paracetamol)") {
		t.Error("an exact containment is Same, not Near")
	}
}
