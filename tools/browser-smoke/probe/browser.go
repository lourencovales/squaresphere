// Package probe holds the browser and credential plumbing the browser-smoke
// commands share: the Chrome for Testing path, the dev.env reader, a launcher
// that wires chromedp to chrome-headless-shell at a given viewport, and the
// prefers-color-scheme emulation step.
//
// It exists so a command's main.go says what it measures instead of restating
// the allocator flags. Nothing here is imported by the root webmail module:
// this is the nested browser module, deliberately outside go test and CI.
package probe

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

const (
	// ChromePath is chrome-headless-shell, provisioned per the README from the
	// Chrome for Testing last-known-good manifest.
	ChromePath = "/home/claude/.cache/chrome-headless-shell/chrome-headless-shell-linux64/chrome-headless-shell"

	// DevEnvPath is the dev credential file. It lives outside the repo and its
	// values are never printed.
	DevEnvPath = "/home/claude/webmail-dev/dev.env"
)

// Launch starts chrome-headless-shell with a viewport of w×h CSS pixels and
// returns a chromedp context whose browser lives for at most budget. The
// returned cancel releases the browser and the context.
func Launch(w, h int, budget time.Duration) (context.Context, context.CancelFunc) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(ChromePath),
		chromedp.NoSandbox,
		chromedp.DisableGPU,
		// chrome-headless-shell is already a headless binary and rejects the
		// --headless flag chromedp would otherwise pass.
		chromedp.Flag("headless", false),
		chromedp.WindowSize(w, h),
	)
	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, ctxCancel := chromedp.NewContext(allocCtx)
	ctx, timeoutCancel := context.WithTimeout(ctx, budget)
	return ctx, func() {
		timeoutCancel()
		ctxCancel()
		allocCancel()
	}
}

// SetColorScheme emulates prefers-color-scheme ("light" or "dark") for the
// tab. It runs as a step on the already-allocated tab, so it precedes the first
// navigation: the first paint and the color-scheme meta both resolve to it.
func SetColorScheme(scheme string) chromedp.Action[chromedp.Void] {
	media := "light"
	if scheme == "dark" {
		media = "dark"
	}
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := chromedp.Call(ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
			Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: media}},
		})
		return err
	})
}

// LoadDevEnv parses the source-style dev.env into a key/value map. Values are
// never printed. Callers name the keys they need.
func LoadDevEnv(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	vals := map[string]string{}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		vals[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	// ADR-0034 fallback window: the dev environment file still carries the
	// legacy WEBMAIL_ spellings, so alias them to their SQUARESPHERE_ names;
	// an explicit new-name key wins. Removed at v2.1.
	for k, v := range vals {
		if rest, ok := strings.CutPrefix(k, "WEBMAIL_"); ok {
			alias := "SQUARESPHERE_" + rest
			if _, exists := vals[alias]; !exists {
				vals[alias] = v
			}
		}
	}
	if len(vals) == 0 {
		return nil, errors.New("no key/value lines found")
	}
	return vals, nil
}

// Credentials reads the test account's login from the dev env file.
func Credentials() (user, pass string, err error) {
	env, err := LoadDevEnv(DevEnvPath)
	if err != nil {
		return "", "", err
	}
	user, pass = env["SQUARESPHERE_TEST1_USER"], env["SQUARESPHERE_TEST1_PASS"]
	if user == "" || pass == "" {
		return "", "", errors.New("SQUARESPHERE_TEST1_USER/PASS missing from " + DevEnvPath)
	}
	return user, pass, nil
}
