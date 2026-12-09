// Address comparison for internationalized email (RFC 6531 EAI).
//
// The wire keeps addresses exactly as the user typed them — an EAI mailbox may
// arrive with its domain as a U-label (Unicode) or an A-label (punycode), and
// both are the same mailbox. Comparison sites must not treat the two spellings
// as two people, and must not assume the server normalized anything: the
// modern-server reference leaves EAI normalization to the client
// (docs/research/07-stalwart-server-practice.md §4).
package mailparse

import (
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/text/unicode/norm"
)

// idnaProfile maps a domain between its U-label and A-label forms for
// comparison. The Lookup profile is the RFC 5891 registration/lookup rules;
// a domain it refuses falls back to case folding, so comparison stays total
// over raw input.
var idnaProfile = idna.Lookup

// CompareKey returns the key two spellings of one email address share: the
// local part NFC-normalized and case-folded, the domain mapped to its A-label
// form and lowercased. Empty input is empty. It is for *comparisons only* —
// nothing that displays or transmits an address rewrites it.
func CompareKey(address string) string {
	addr := strings.TrimSpace(address)
	if addr == "" {
		return ""
	}
	local, domain, ok := cutAddress(addr)
	localKey := strings.ToLower(norm.NFC.String(local))
	if !ok {
		return localKey
	}
	domainKey, err := idnaProfile.ToASCII(strings.ToLower(domain))
	if err != nil {
		// A domain the profile refuses stays comparable through case folding.
		domainKey = strings.ToLower(domain)
	}
	return localKey + "@" + domainKey
}

// cutAddress splits an address into local part and domain at the last @, so a
// quoted local part containing @ still splits at the domain boundary.
func cutAddress(addr string) (local, domain string, ok bool) {
	i := strings.LastIndexByte(addr, '@')
	if i < 0 {
		return addr, "", false
	}
	return addr[:i], addr[i+1:], true
}
