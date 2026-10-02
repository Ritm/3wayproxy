package browser

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/playwright-community/playwright-go"
)

// TestCarrierPageE2E verifies the reworked /play.html (snake cover) in
// tunnel mode: with ?ws=&shard=&session= the carrier must connect to the
// local relay's real WebSocket and become ready; tunDeliver binding must
// carry downlink bytes to the Go side.
// Run: go test -run TestCarrierPageE2E -v -timeout 120s ./browser/  (relay on :8100)
func TestCarrierPageE2E(t *testing.T) {
	const base = "http://127.0.0.1:8100"
	url := base + "/play.html?ws=ws%3A%2F%2F127.0.0.1%3A8100%2Fws%2Fplay&shard=0&session=9000012399999901"

	mgr, err := NewManager(context.Background(), Config{Headless: true})
	if err != nil {
		t.Skipf("no system chrome / playwright: %v", err)
	}
	defer mgr.Close()

	b, err := mgr.browserInstance()
	if err != nil {
		t.Fatalf("browser: %v", err)
	}
	bctx, err := b.NewContext(playwright.BrowserNewContextOptions{
		IgnoreHttpsErrors: playwright.Bool(true),
	})
	if err != nil {
		t.Fatalf("context: %v", err)
	}
	defer bctx.Close()
	if err := bctx.AddInitScript(playwright.Script{Content: playwright.String(StealthInitScript)}); err != nil {
		t.Fatalf("init script: %v", err)
	}
	page, err := bctx.NewPage()
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	defer page.Close()

	// downlink capture — what the Go dialer wires via exposeBinding
	var mu sync.Mutex
	var got [][]byte
	page.ExposeBinding("tunDeliver", func(_ *playwright.BindingSource, args ...interface{}) interface{} {
		if len(args) == 1 {
			mu.Lock()
			got = append(got, []byte(args[0].(string)))
			mu.Unlock()
		}
		return nil
	}, false)

	if _, err := page.Goto(url, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateLoad,
		Timeout:   playwright.Float(30000),
	}); err != nil {
		t.Fatalf("goto: %v", err)
	}

	// carrier must be ready within 20 s (real WS handshake with relay)
	deadline := time.Now().Add(20 * time.Second)
	for {
		v, err := page.Evaluate(`() => !!(window.__carrier && window.__carrier.isReady())`)
		if err == nil {
			if b, _ := v.(bool); b {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("carrier not ready within 20 s (WS handshake failed)")
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Log("carrier ready (WS handshake with relay done)")

	// game cover must be alive too (visitor-visible part of the page)
	time.Sleep(1500 * time.Millisecond)
	score, _ := page.Evaluate(`() => document.getElementById('score').textContent`)
	lenV, _ := page.Evaluate(`() => document.getElementById('len').textContent`)
	t.Logf("snake cover alive: score=%v len=%v", score, lenV)

	// downlink: carrier delivers a fragment to the native binding (simulated
	// by calling tunDeliver as ws_carrier.js does on TYPE_FRAGMENT receive)
	if _, err := page.Evaluate(`() => {
		const b = new ArrayBuffer(20); const v = new DataView(b);
		v.setUint8(0, 0x04); // TYPE_FRAGMENT
		window.tunDeliver(btoa(String.fromCharCode(...new Uint8Array(b))));
		return true;
	}`); err != nil {
		t.Fatalf("tunDeliver eval: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			t.Logf("tunDeliver received %d frame(s), first len=%d", n, len(got[0]))
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("tunDeliver binding never fired")
		}
		time.Sleep(200 * time.Millisecond)
	}
}
