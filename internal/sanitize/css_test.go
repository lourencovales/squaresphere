package sanitize

import "testing"

func TestSafeStyleValue(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		// Plain declarations survive.
		{"#c00", true},
		{"12px", true},
		{"bold", true},
		{"linear-gradient(#fff, #000)", true},
		{"rgba(0, 0, 0, 0.5)", true},
		{"1px solid #ccc", true},

		// Resource loads and wrapper indirection are rejected.
		{"url(http://evil.example/x.png)", false},
		{"URL(http://evil.example/x.png)", false},
		{"url (http://evil.example/x.png)", false},
		{"url('http://evil.example/x.png')", false},
		{"url(javascript:alert(1))", false},
		{"url(//evil.example/x)", false},
		{"image-set('http://evil.example/x.png' 1x)", false},
		{"-webkit-image-set(url(http://evil.example/x.png) 1x)", false},
		{"var(--brand)", false},
		{"var(--brand, url(http://evil.example/x))", false},
		{"env(safe-area-inset-top)", false},
		{"attr(data-src)", false},
		{"expression(alert(1))", false},
		{"progid:DXImageTransform.Microsoft.AlphaImageLoader(src=...) ", false},
		{"behavior:url(#default#time2)", false},
		{"@import 'http://evil.example/x.css'", false},
		{"javascript:alert(1)", false},
		{"data:image/png;base64,AAAA", false},
		{"http://evil.example/x", false},
		{`\75 rl(http://evil.example/x)`, false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			if got := safeStyleValue(tt.value); got != tt.want {
				t.Errorf("safeStyleValue(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestSafePositionValue(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		{"static", true},
		{"relative", true},
		{" fixed", false},
		{"fixed", false},
		{"sticky", false},
		{"absolute", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			if got := safePositionValue(tt.value); got != tt.want {
				t.Errorf("safePositionValue(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestInlineStylePropertyAllowlist(t *testing.T) {
	out := sanitize(t, `<div style="color:#c00;background-image:url(http://evil.example/x.png);padding:4px">t</div>`)

	assertContains(t, out, "color: #c00", "padding: 4px")
	assertNotContains(t, out, "background-image", "url(", "evil.example")
}

func TestInlineStyleRejectsIndirection(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		forbidden []string
		wanted    []string
	}{
		{
			name:      "custom property wrapper",
			in:        `<div style="--bg:url(http://evil.example/x.png);color:#000">t</div>`,
			forbidden: []string{"--bg", "url(", "evil.example"},
			wanted:    []string{"color: #000"},
		},
		{
			name:      "var fallback",
			in:        `<div style="background:var(--x,url(http://evil.example/x))">t</div>`,
			forbidden: []string{"var(", "url(", "evil.example", "background"},
		},
		{
			name:      "env wrapper",
			in:        `<div style="padding:env(safe-area-inset-top)">t</div>`,
			forbidden: []string{"env(", "padding"},
		},
		{
			name:      "image-set",
			in:        `<div style="background-image:image-set('http://evil.example/x.png' 1x)">t</div>`,
			forbidden: []string{"image-set", "background-image", "evil.example"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := sanitize(t, tt.in)
			assertNotContains(t, out, tt.forbidden...)
			assertContains(t, out, tt.wanted...)
		})
	}
}

func TestInlineStyleRejectsPositioning(t *testing.T) {
	for _, pos := range []string{"fixed", "sticky", "absolute"} {
		t.Run(pos, func(t *testing.T) {
			out := sanitize(t, `<div style="position:`+pos+`;top:0;left:0">overlay</div>`)
			assertNotContains(t, out, pos, "position")
			assertContains(t, out, "overlay")
		})
	}
}

func TestInlineStyleKeepsRelativePositioning(t *testing.T) {
	out := sanitize(t, `<span style="position:relative;top:1px">nudge</span>`)

	assertContains(t, out, "position: relative", "top: 1px")
}
