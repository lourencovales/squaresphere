package managesieve

import (
	"strings"
	"testing"
)

func TestBuildScript(t *testing.T) {
	rules := []Rule{
		{Field: FieldHeader, Op: OpContains, Key: "List-Id", Value: "news", Action: ActionMove, Target: "News", Stop: true},
		{Field: FieldSize, Op: OpOver, Value: "1M", Action: ActionMarkRead},
		{Field: FieldFrom, Op: OpIs, Value: "boss@example.org", Action: ActionRedirect, Target: "alerts@example.org"},
		{Field: FieldAll, Action: ActionVacation, Target: "Away", Message: "Back Monday"},
	}
	got, err := BuildScript(rules)
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	want := `require ["fileinto", "imap4flags", "vacation"];

if header :contains "List-Id" "news" {
  fileinto "News";
  stop;
}
if size :over 1M {
  addflag "\Seen";
}
if header :is "From" "boss@example.org" {
  redirect "alerts@example.org";
}
if true {
  vacation :subject "Away" "Back Monday";
}
`
	if got != want {
		t.Errorf("script =\n%s\nwant\n%s", got, want)
	}
}

func TestBuildScriptEscapesQuotes(t *testing.T) {
	got, err := BuildScript([]Rule{
		{Field: FieldSubject, Op: OpContains, Value: `a "b\c`, Action: ActionMove, Target: `New "folder"`},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if !strings.Contains(got, `:contains "Subject" "a \"b\\c"`) {
		t.Errorf("value not escaped: %s", got)
	}
	if !strings.Contains(got, `fileinto "New \"folder\""`) {
		t.Errorf("target not escaped: %s", got)
	}
}

func TestBuildScriptNoRequire(t *testing.T) {
	got, err := BuildScript([]Rule{{Field: FieldAll, Action: ActionDiscard}})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if strings.Contains(got, "require") {
		t.Errorf("script has a require line with no extensions: %s", got)
	}
	if got != "if true {\n  discard;\n}\n" {
		t.Errorf("script = %q", got)
	}
}

func TestBuildScriptRejectsBadRule(t *testing.T) {
	cases := map[string][]Rule{
		"move without folder": {{Field: FieldAll, Action: ActionMove}},
		"redirect without address": {
			{Field: FieldAll, Action: ActionRedirect},
		},
		"bad size":            {{Field: FieldSize, Op: OpOver, Value: "big", Action: ActionDiscard}},
		"bad operator":        {{Field: FieldHeader, Op: OpOver, Key: "X", Value: "y", Action: ActionDiscard}},
		"header without name": {{Field: FieldHeader, Op: OpContains, Value: "y", Action: ActionDiscard}},
		"unknown action":      {{Field: FieldAll, Action: "explode"}},
	}
	for name, rules := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := BuildScript(rules); err == nil {
				t.Errorf("BuildScript(%+v) succeeded, want an error", rules)
			}
		})
	}
}

// TestBuildScriptRejectsLineBreaks proves a value carrying a raw CR or LF (a
// quoted Sieve string cannot hold one) is rejected rather than rendered as an
// invalid or split script.
func TestBuildScriptRejectsLineBreaks(t *testing.T) {
	cases := map[string]Rule{
		"match value": {Field: FieldSubject, Op: OpContains, Value: "a\rb", Action: ActionDiscard},
		"header name": {Field: FieldHeader, Op: OpContains, Key: "X\nY", Value: "z", Action: ActionDiscard},
		"target":      {Field: FieldAll, Action: ActionMove, Target: "News\n"},
		"message":     {Field: FieldAll, Action: ActionVacation, Target: "Away", Message: "back\r\nnow"},
	}
	for name, rule := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := BuildScript([]Rule{rule})
			if err == nil {
				t.Fatalf("BuildScript(%+v) = %q, want a line-break error", rule, got)
			}
			if !strings.Contains(err.Error(), "line break") {
				t.Errorf("error = %v, want it to name the line break", err)
			}
		})
	}
}
