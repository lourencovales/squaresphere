# Review-03 evidence (small, read-only)

## Pre-change TestKeyboardScriptBindsShortcuts (dd4c0a6)

From `git show dd4c0a6:internal/server/assets_test.go`, lines 547–583 verbatim:

```go
func TestKeyboardScriptBindsShortcuts(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`[data-message-row]`,
		`data-shortcut-action`,
		`"webmail:shortcut"`,
		`case "j":`,
		`case "k":`,
		`case "o":`,
		`case "Enter":`,
		`case "r":`,
		`case "d":`,
		`case "f":`,
		`case "s":`,
		`case "l":`,
		`case "a":`,
		`data-attention-submit`,
		`moveToAttention("reply-later")`,
		`moveToAttention("set-aside")`,
		`case "x":`,
		`case ";":`,
		`case "/":`,
		`case "Escape":`,
		`"webmail:selection-toggle"`,
		`"webmail:selection-clear"`,
		`[data-bulk-actions]`,
		`case "?":`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("keyboard.js missing %q", want)
		}
	}
}
```

## Scoped gate output

Command: `go test ./internal/server/ -run 'TestShortcutTableCoversTheDispatcher|TestKeyboardScriptBindsShortcuts' -count=1`

Output verbatim (stdout/stderr combined, exit status 0):

```
ok  	git.assilvestrar.club/lourenco/webmail/internal/server	0.022s
```
