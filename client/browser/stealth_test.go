package browser

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/playwright-community/playwright-go"
)

// openStealthedPage mirrors the stealth setup in dialer.open(): context with
// IgnoreHttpsErrors, AddInitScript(StealthInitScript), page, CDP UA override,
// goto. Returns page + cleanup.
func openStealthedPage(mgr *Manager, url string) (playwright.Page, func(), error) {
	b, err := mgr.browserInstance()
	if err != nil {
		return nil, nil, err
	}
	bctx, err := b.NewContext(playwright.BrowserNewContextOptions{
		IgnoreHttpsErrors: playwright.Bool(true),
	})
	if err != nil {
		return nil, nil, err
	}
	if err := bctx.AddInitScript(playwright.Script{Content: playwright.String(StealthInitScript)}); err != nil {
		_ = bctx.Close()
		return nil, nil, err
	}
	page, err := bctx.NewPage()
	if err != nil {
		_ = bctx.Close()
		return nil, nil, err
	}
	cleanup := func() {
		_ = page.Close()
		_ = bctx.Close()
	}
	if cdp, err := bctx.NewCDPSession(page); err == nil {
		if ua, err2 := page.Evaluate(`() => navigator.userAgent`); err2 == nil {
			uaStr, _ := ua.(string)
			cleaned := strings.ReplaceAll(uaStr, "HeadlessChrome/", "Chrome/")
			_, _ = cdp.Send("Network.setUserAgentOverride", map[string]interface{}{
				"userAgent":      cleaned,
				"acceptLanguage": "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7",
			})
		}
	}
	if _, err := page.Goto(url, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateLoad,
		Timeout:   playwright.Float(30000),
	}); err != nil {
		cleanup()
		return nil, nil, err
	}
	return page, cleanup, nil
}

// TestStealthVerification opens the relay's chess page in headless system
// Chrome and asserts the automation traces are hidden:
//   - navigator.webdriver === undefined
//   - User-Agent has no "HeadlessChrome"
//   - accept-language carries the ru-RU override
//
// The tunnel carrier (WS handshake, sendBase64) is covered by the real
// end-to-end run; this test isolates the fingerprint layer.
// Run: go test -run TestStealthVerification -v ./browser/   (needs relay on :8100)
func TestStealthVerification(t *testing.T) {
	base := "http://127.0.0.1:8100/"
	mgr, err := NewManager(context.Background(), Config{Headless: true})
	if err != nil {
		t.Skipf("no system chrome / playwright: %v", err)
	}
	defer mgr.Close()

	page, cleanup, err := openStealthedPage(mgr, base)
	if err != nil {
		t.Fatalf("open page: %v", err)
	}
	defer cleanup()

	wd, err := page.Evaluate(`() => String(navigator.webdriver)`)
	if err != nil {
		t.Fatalf("webdriver eval: %v", err)
	}
	if s, _ := wd.(string); s != "undefined" {
		t.Errorf("navigator.webdriver = %q, want \"undefined\"", s)
	}

	ua, err := page.Evaluate(`() => navigator.userAgent`)
	if err != nil {
		t.Fatalf("ua eval: %v", err)
	}
	if uas, _ := ua.(string); strings.Contains(uas, "HeadlessChrome") {
		t.Errorf("UA still contains HeadlessChrome: %q", uas)
	}
	t.Logf("UA = %q", ua)

	al, err := page.Evaluate(`() => navigator.language + " | " + (navigator.languages || []).join(",")`)
	if err != nil {
		t.Fatalf("lang eval: %v", err)
	}
	t.Logf("accept-language: %v", al)
	if !strings.Contains(strings.ToLower(al.(string)), "ru") {
		t.Errorf("accept-language lacks ru: %v", al)
	}

	// give the page a moment to settle any lazy fingerprint eval
	_ = time.Second
	t.Log("stealth OK")
}
