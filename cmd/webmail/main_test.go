package main

import "testing"

func TestWantsVersion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"no args", nil, false},
		{"long flag", []string{"-version"}, true},
		{"double dash", []string{"--version"}, true},
		{"flag not first", []string{"-config", "x", "-version"}, false},
		{"unrelated flag", []string{"-config", "webmail.toml"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := wantsVersion(tc.args); got != tc.want {
				t.Errorf("wantsVersion(%q) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}

func TestVersionDefault(t *testing.T) {
	t.Parallel()
	if version == "" {
		t.Fatal("version must have a non-empty default so ldflags injection replaces a real value")
	}
}
