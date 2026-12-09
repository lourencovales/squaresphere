package mailparse

import "testing"

// TestCompareKeyMatchesULabelAndALabel proves internationalized domains
// compare equal across their wire forms: a U-label address and its A-label
// punycode form are one mailbox to every comparison the app makes (recipient
// dedupe, contact matching, iMIP attendee matching). The wire keeps what the
// user typed; only comparisons normalize. The A-label literal is the RFC
// 3490/3492 canonical example (bücher → xn--bcher-kva), not a value this
// package computed.
func TestCompareKeyMatchesULabelAndALabel(t *testing.T) {
	ulabel := "user@bücher.example"
	alabel := "user@xn--bcher-kva.example"

	if CompareKey(ulabel) != CompareKey(alabel) {
		t.Errorf("CompareKey(%q) = %q != CompareKey(%q) = %q: the two wire forms of one domain must share a comparison key",
			ulabel, CompareKey(ulabel), alabel, CompareKey(alabel))
	}
}

// TestCompareKeyMatchesUnicodeNormalisationForms proves two Unicode spellings
// of the same domain share a key regardless of normalisation form — a property
// test needing no punycode literal: NFC and NFD encodings of ä must compare
// equal, since the server may carry either.
func TestCompareKeyMatchesUnicodeNormalisationForms(t *testing.T) {
	nfc := "user@b\u00fccher.example"  // precomposed ä
	nfd := "user@bu\u0308cher.example" // decomposed a + combining diaeresis
	if CompareKey(nfc) != CompareKey(nfd) {
		t.Errorf("CompareKey(%q) = %q != CompareKey(%q) = %q: the two normalisation forms of one domain must share a key",
			nfc, CompareKey(nfc), nfd, CompareKey(nfd))
	}
}

// TestCompareKeyNormalizesCaseAndWhitespace proves the key is case- and
// whitespace-insensitive, the behavior every comparison site already relied on.
func TestCompareKeyNormalizesCaseAndWhitespace(t *testing.T) {
	if CompareKey("  Alice@Example.ORG ") != CompareKey("alice@example.org") {
		t.Errorf("case and whitespace variants do not share a comparison key: %q vs %q",
			CompareKey("  Alice@Example.ORG "), CompareKey("alice@example.org"))
	}
}

// TestCompareKeyKeepsASCIIStable proves a pure-ASCII address is unchanged
// apart from case folding, so existing comparisons behave exactly as before.
func TestCompareKeyKeepsASCIIStable(t *testing.T) {
	if got, want := CompareKey("Alice@Example.org"), "alice@example.org"; got != want {
		t.Errorf("CompareKey = %q, want %q", got, want)
	}
}

// TestCompareKeyEmptyAndBare proves the degenerate inputs: empty is empty, and
// a string with no @ is folded whole rather than mangled by a domain split.
func TestCompareKeyEmptyAndBare(t *testing.T) {
	if got := CompareKey(""); got != "" {
		t.Errorf("CompareKey(\"\") = %q, want empty", got)
	}
	if got, want := CompareKey("plain-local-part"), "plain-local-part"; got != want {
		t.Errorf("CompareKey bare = %q, want %q", got, want)
	}
}

// TestCompareKeyToleratesUnconvertibleDomains proves a domain the IDNA mapping
// refuses (e.g. a hyphen-leading label, legal on the wire though not in IDNA)
// falls back to case folding rather than erroring or emptying: comparison must
// stay total, because every comparison site feeds it raw input.
func TestCompareKeyToleratesUnconvertibleDomains(t *testing.T) {
	a := CompareKey("user@-odd.example")
	b := CompareKey("USER@-ODD.EXAMPLE")
	if a == "" || a != b {
		t.Errorf("unconvertible domain keys = %q vs %q: want equal, non-empty", a, b)
	}
}
