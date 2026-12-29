package devicert

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/steelseries/golisp"
)

const onboardTestSpec = `
(device 0x10380002
    (usage-page 0xffc0)
    (usage 0x0001)
    (support-onboard-profiles)

    (define (get_onboard_configs)
        (list
            { name: { characters: '(65 0 0) } guid: { bytes: '(1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16) } }
            { name: { characters: '(66 0 0) } guid: { bytes: '(255 255 255 255 255 255 255 255 255 255 255 255 255 255 255 255) } }))

    (define (map_onboard_profile_to_config index config_id)
        (set-onboard-profile-config 0x10380002 index config_id))

    (define (onboard_profile_config_switch index)
        (let ((configId (get-onboard-profile-config 0x10380002 index)))
            (device-event 0x10380002 PROCESSINCORE (lisp->json { switchConfig: { configId: configId }})))))
`

type eventHooks struct {
	nopHooks
	events []map[string]any
}

func (h *eventHooks) DeviceEvent(_ uint32, _ string, data map[string]any) {
	h.events = append(h.events, data)
}

// The core reads the onboard profiles as settings maps, and records which
// configuration each slot holds so the device's profile key switches GG
// to it (onboard_profile_config_switch, as in standard-boilerplate.lsp).
func TestOnboardProfiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "onboard.lsp"), []byte(onboardTestSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	hooks := &eventHooks{}
	rt, err := New(dir, dir, nullTransport{}, hooks)
	if err != nil {
		t.Fatal(err)
	}
	d, err := rt.Device(0x10380002)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := d.OnboardConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 2 {
		t.Fatalf("%d profiles, want 2: %v", len(profiles), profiles)
	}
	g, _ := profiles[1]["guid"].(map[string]any)
	if b, _ := g["bytes"].([]any); len(b) != 16 || b[0] != int64(255) {
		t.Fatalf("slot 2 guid %v", profiles[1]["guid"])
	}

	d.SetOnboardConfig(0, "cfg-a")
	if _, err := d.Call("map_onboard_profile_to_config", golisp.IntegerWithValue(1), golisp.StringWithValue("cfg-b")); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []int64{1, 0, 4} {
		if _, err := d.Call("onboard_profile_config_switch", golisp.IntegerWithValue(slot)); err != nil {
			t.Fatal(err)
		}
	}
	var got []any
	for _, ev := range hooks.events {
		if sc, ok := ev["switchConfig"].(map[string]any); ok {
			got = append(got, sc["configId"])
		}
	}
	if want := []any{"cfg-b", "cfg-a", ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("switchConfig events %v, want %v", got, want)
	}
}
