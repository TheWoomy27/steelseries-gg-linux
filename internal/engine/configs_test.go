package engine

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ggl/internal/devicert"
	"ggl/internal/hid"
	"ggl/internal/httpx"
)

// A mouse with the standard post_deploy, which stores the settings (0x11)
// when its flag is the integer 1.
const storeSpec = `
(device 0x10380006
    (usage-page 0xffc0)
    (usage 0x0001)
    (struct lighting_settings
        (unaligned)
        (field report_id uint8 (constant 0x00))
        (field command uint8 (constant 0x23))
        (field brightness uint8))
    (api lighting_settings
        (api-write HID (chunk HIDIO 65 payload)))
    (struct key_mapping
        (unaligned)
        (field function uint8)
        (field key_codes bytearray (size 4)))
    (struct button_mappings
        (unaligned)
        (field report_id uint8 (constant 0x00))
        (field command uint8 (constant 0x2a))
        (field buttons key_mapping (repeat 1)))
    (api button_mappings
        (api-write HID (chunk HIDIO 65 payload)))
    (struct save_to_flash
        (unaligned)
        (field report_id uint8 (constant 0x00))
        (field command uint8 (constant 0x11)))
    (api save_to_flash
        (api-write HID (chunk HIDIO 65 payload)))
    (define (post_deploy save-to-flash)
        (when (eq? save-to-flash 1)
            (write-to-device 0x10380006 "{\"save_to_flash\": []}" #t))))
`

// storeTransport records reports as hex and fails those starting with one
// in fail.
type storeTransport struct {
	sent []string
	fail string
}

func (s *storeTransport) Chunk(_ devicert.Target, _, _ int, data []byte, _ bool, _, _ time.Duration) ([]byte, error) {
	r := fmt.Sprintf("%x", data[1:])
	s.sent = append(s.sent, r)
	if s.fail != "" && strings.HasPrefix(r, s.fail) {
		return nil, errors.New("timed out")
	}
	return nil, nil
}

func (s *storeTransport) Connected(devicert.Target) bool { return true }

// Saving in GG (PUT /configuration) stores the settings on the devices
// storesSettings lists, as the Windows Engine does, and on no others yet.
func TestSaveStoresSettings(t *testing.T) {
	const aerox9, other = 0x1038185a, 0x10380006
	bound := `"bindings":[{"trigger":"{\"hidCode\":4,\"page\":1,\"type\":0,\"direction\":1}","type":"transparent_macro",
		"transparent_macro_data":"{\"hidCode\":5,\"page\":1,\"type\":2}"}],`
	dim, button4 := `{"lighting_settings":{"brightness":1}}`, `{"button_mappings":{"buttons":[{"function":4,"key_codes":[0,0,0,0]}]}}`
	const spare, own = "2a51a5000000", "2a0400000000" // button 4 sending a spare key, and itself
	for _, c := range []struct {
		name           string
		product        uint32
		bindings       string
		settings, fail string
		want           string
	}{
		{name: "save", product: aerox9, settings: dim, want: "2301 11"},
		{name: "device not listed", product: other, settings: dim, want: "2301"},
		{name: "setting not taken", product: aerox9, settings: dim, fail: "23", want: "2301"},
		// Stored with its spare, the button would do nothing without ggd.
		{name: "bound button", product: aerox9, bindings: bound, settings: button4, want: spare + " " + own + " 11 " + spare},
		{name: "own mapping not taken", product: aerox9, bindings: bound, settings: button4, fail: own, want: spare + " " + own + " " + spare},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _, tr := storeEngine(t, c.product)
			tr.fail = c.fail
			e.save(t, `{`+c.bindings+`"settings":`+c.settings+`}`)
			if got := strings.Join(tr.sent, " "); got != c.want {
				t.Errorf("sent %s, want %s", got, c.want)
			}
		})
	}
}

// Saved while the mouse sleeps, the settings are kept for its spec to
// write when it wakes (rewrite-cached-values).
func TestSaveAsleepKeepsSettings(t *testing.T) {
	e, l, tr := storeEngine(t, 0x1038185a)
	l.linkKnown, tr.fail = true, "23"
	e.save(t, `{"settings":{"lighting_settings":{"brightness":2}}}`)
	if b := l.primary().WantedValues("lighting_settings")["brightness"]; b != 2.0 {
		t.Errorf("brightness %v kept for waking, want 2", b)
	}
	if got := strings.Join(tr.sent, " "); got != "2302" {
		t.Errorf("sent %s, want nothing stored", got)
	}
}

// save sends a configuration as GG's Save button does.
func (e *Engine) save(t *testing.T, body string) {
	t.Helper()
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/configuration/c1", strings.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
}

// storeEngine is an Engine with a connected mouse of storeSpec, listed in
// the catalog as product.
func storeEngine(t *testing.T, product uint32) (*Engine, *liveDevice, *storeTransport) {
	t.Helper()
	e := syncEngine(t, `{}`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test.lsp"), []byte(storeSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := &storeTransport{}
	rt, err := devicert.New(dir, dir, tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := rt.Device(0x10380006)
	if err != nil {
		t.Fatal(err)
	}
	l := &liveDevice{dbID: 1, cat: &catalogDevice{ID: 1, ProductID: product, Name: "mouse"}, physical: map[uint32]*devicert.Decl{d.ID: d}}
	e.live = map[int]*liveDevice{1: l}
	e.hid, e.soft.player = hid.NewManager(nil), &fakePlayer{}
	e.srv = httpx.NewServer("engine", "")
	e.routes()
	return e, l, tr
}
