// This file holds the rule model the filter editor's builder renders and the
// Sieve generator it hands off to the raw editor. The generator covers only the
// baseline the builder exposes; anything outside it is edited as raw Sieve. The
// output is deterministic so the same rules always render the same script.
package managesieve

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Condition fields the builder supports.
const (
	FieldAll     = "all"
	FieldHeader  = "header"
	FieldFrom    = "from"
	FieldTo      = "to"
	FieldSubject = "subject"
	FieldSize    = "size"
)

// Condition operators the builder supports. contains/is/matches apply to header
// tests; over/under apply to the size test.
const (
	OpContains = "contains"
	OpIs       = "is"
	OpMatches  = "matches"
	OpOver     = "over"
	OpUnder    = "under"
)

// Actions the builder supports.
const (
	ActionMove     = "move"
	ActionMarkRead = "markread"
	ActionRedirect = "redirect"
	ActionDiscard  = "discard"
	ActionKeep     = "keep"
	ActionVacation = "vacation"
)

// Rule is one builder rule: a condition and the action taken when it matches.
// The zero value is an "all messages" rule that keeps the message, which the
// generator renders as a no-op on every message.
type Rule struct {
	// Field selects the condition: FieldAll, FieldHeader, FieldFrom, FieldTo,
	// FieldSubject or FieldSize.
	Field string
	// Op is the match operator: OpContains/OpIs/OpMatches for a header test, or
	// OpOver/OpUnder for a size test.
	Op string
	// Key is the header name for FieldHeader (ignored by the derived fields).
	Key string
	// Value is the text to match, or the size literal (e.g. "1M") for FieldSize.
	Value string

	// Action is the action taken when the condition matches.
	Action string
	// Target is the destination folder (move/fileinto), redirect address, or
	// vacation subject.
	Target string
	// Message is the vacation auto-reply body.
	Message string
	// Stop adds a `stop` after the action, ending rule evaluation.
	Stop bool
}

// BuildScript renders rules as a Sieve script. It returns an error when a rule
// the builder cannot express is supplied, so a malformed rule is surfaced
// instead of silently dropped; the caller shows that error and keeps the raw
// editor available.
func BuildScript(rules []Rule) (string, error) {
	requires := map[string]bool{}
	var body strings.Builder
	for i, r := range rules {
		// A Sieve quoted string cannot hold a raw CR or LF, so a value
		// carrying one (e.g. injected through a POST) is rejected rather than
		// rendered as a broken or split script.
		for _, f := range [...]struct{ name, value string }{
			{"header name", r.Key},
			{"match value", r.Value},
			{"target", r.Target},
			{"message", r.Message},
		} {
			if strings.ContainsAny(f.value, "\r\n") {
				return "", fmt.Errorf("rule %d: %s contains a line break", i+1, f.name)
			}
		}
		cond, err := condition(r)
		if err != nil {
			return "", fmt.Errorf("rule %d: %w", i+1, err)
		}
		lines, req, err := actions(r)
		if err != nil {
			return "", fmt.Errorf("rule %d: %w", i+1, err)
		}
		for _, e := range req {
			requires[e] = true
		}
		body.WriteString(cond)
		body.WriteString(" {\n")
		for _, line := range lines {
			body.WriteString("  " + line + "\n")
		}
		body.WriteString("}\n")
	}

	var out strings.Builder
	if names := sortedKeys(requires); len(names) > 0 {
		out.WriteString("require [")
		quoted := make([]string, len(names))
		for i, n := range names {
			quoted[i] = sieveQuote(n)
		}
		out.WriteString(strings.Join(quoted, ", "))
		out.WriteString("];\n\n")
	}
	out.WriteString(body.String())
	return out.String(), nil
}

// condition renders a rule's test, as the header of an `if` statement.
func condition(r Rule) (string, error) {
	op, err := matchOp(r.Field, r.Op)
	if err != nil {
		return "", err
	}
	switch r.Field {
	case FieldAll:
		return "if true", nil
	case FieldHeader:
		if strings.TrimSpace(r.Key) == "" {
			return "", errors.New("a header rule needs a header name")
		}
		return "if header " + op + " " + sieveQuote(r.Key) + " " + sieveQuote(r.Value), nil
	case FieldFrom, FieldTo, FieldSubject:
		header := strings.ToUpper(r.Field[:1]) + r.Field[1:]
		return "if header " + op + " " + sieveQuote(header) + " " + sieveQuote(r.Value), nil
	case FieldSize:
		if !validSize(r.Value) {
			return "", fmt.Errorf("size %q must be digits with an optional K, M or G suffix", r.Value)
		}
		return "if size " + op + " " + r.Value, nil
	default:
		return "", fmt.Errorf("unknown match field %q", r.Field)
	}
}

// matchOp maps the builder's field/operator pair onto a Sieve test operator.
func matchOp(field, op string) (string, error) {
	switch field {
	case FieldAll:
		return "", nil
	case FieldHeader, FieldFrom, FieldTo, FieldSubject:
		switch op {
		case OpContains, OpIs, OpMatches:
			return ":" + op, nil
		}
		return "", fmt.Errorf("operator %q is not valid for a header match", op)
	case FieldSize:
		switch op {
		case OpOver, OpUnder:
			return ":" + op, nil
		}
		return "", fmt.Errorf("operator %q is not valid for a size match", op)
	default:
		return "", fmt.Errorf("unknown match field %q", field)
	}
}

// actions renders a rule's action block and the Sieve extensions it needs.
func actions(r Rule) (lines, requires []string, err error) {
	switch r.Action {
	case ActionMove:
		if strings.TrimSpace(r.Target) == "" {
			return nil, nil, errors.New("move needs a destination folder")
		}
		lines = []string{"fileinto " + sieveQuote(r.Target) + ";"}
		requires = []string{"fileinto"}
	case ActionMarkRead:
		lines = []string{`addflag "\Seen";`}
		requires = []string{"imap4flags"}
	case ActionRedirect:
		if strings.TrimSpace(r.Target) == "" {
			return nil, nil, errors.New("redirect needs an address")
		}
		lines = []string{"redirect " + sieveQuote(r.Target) + ";"}
	case ActionDiscard:
		lines = []string{"discard;"}
	case ActionKeep, "":
		lines = []string{"keep;"}
	case ActionVacation:
		if strings.TrimSpace(r.Target) == "" {
			return nil, nil, errors.New("vacation needs a subject")
		}
		lines = []string{"vacation :subject " + sieveQuote(r.Target) + " " + sieveQuote(r.Message) + ";"}
		requires = []string{"vacation"}
	default:
		return nil, nil, fmt.Errorf("unknown action %q", r.Action)
	}
	if r.Stop {
		lines = append(lines, "stop;")
	}
	return lines, requires, nil
}

// validSize reports whether s is a Sieve size literal: digits with an optional
// K, M or G suffix.
func validSize(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	digits := s
	if last := s[len(s)-1]; last == 'k' || last == 'K' || last == 'm' || last == 'M' || last == 'g' || last == 'G' {
		digits = s[:len(s)-1]
	}
	if digits == "" {
		return false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// sieveQuote renders s as a Sieve quoted string, escaping backslash and
// double-quote.
func sieveQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// sortedKeys returns m's keys in ascending order.
func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
