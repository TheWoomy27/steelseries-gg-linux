package devicert

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

type nullTransport struct{}

func (nullTransport) Chunk(Target, int, int, []byte, bool, time.Duration, time.Duration) ([]byte, error) {
	return nil, nil
}
func (nullTransport) Connected(Target) bool { return false }

// TestLoadAllSpecs evaluates every imported device specification. It needs
// the data imported by gg-setup; point GG_LINUX_DATA at it.
func TestLoadAllSpecs(t *testing.T) {
	data := os.Getenv("GG_LINUX_DATA")
	if data == "" {
		t.Skip("GG_LINUX_DATA not set")
	}
	specs := filepath.Join(data, "engine", "deviceSpecifications")
	rt, err := New(specs, filepath.Join(data, "engine"), nullTransport{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := rt.KnownIDs()
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	failed := 0
	for _, id := range ids {
		if _, err := rt.Device(id); err != nil {
			failed++
			t.Logf("device %#x: %v", id, err)
		}
	}
	counts := map[string]int{}
	for _, e := range rt.LoadErrors {
		i := strings.LastIndex(e, ": ")
		counts[e[i+2:]]++
	}
	type kv struct {
		k string
		v int
	}
	var list []kv
	for k, v := range counts {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].v > list[j].v })
	for i, e := range list {
		if i > 40 {
			break
		}
		t.Logf("%4d  %s", e.v, e.k)
	}
	t.Logf("%d devices, %d failed to declare, %d form errors", len(ids), failed, len(rt.LoadErrors))
}

// TestAeroxRewritesOnPair runs the Aerox 5 Wireless spec's on_mouse_paired,
// which rewrites the settings deployed while the mouse slept when it wakes.
func TestAeroxRewritesOnPair(t *testing.T) {
	data := os.Getenv("GG_LINUX_DATA")
	if data == "" {
		t.Skip("GG_LINUX_DATA not set")
	}
	tr := &recordingTransport{asleep: true}
	rt, err := New(filepath.Join(data, "engine", "deviceSpecifications"), filepath.Join(data, "engine"), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := rt.Device(0x10381852) // the dongle
	if err != nil {
		t.Fatal(err)
	}
	for api, v := range map[string]map[string]any{
		"low_power_gaming_mode_sensor": {"lpgm_mode_on": 1},
		"polling_rate":                 {"level": 2},
	} {
		if err := d.WriteApi(api, v); err == nil {
			t.Fatalf("%s: the write should fail while the mouse sleeps", api)
		}
	}
	tr.asleep, tr.sent = false, nil
	if _, err := d.Call("on_mouse_paired"); err != nil {
		t.Fatalf("on_mouse_paired: %v", err)
	}
	// Tunnelled to the mouse, the commands carry the 0x40 flag.
	var lpgm, polling bool
	for _, c := range tr.sent {
		if len(c.data) >= 3 && c.data[1] == 0x40|0x28 && c.data[2] == 1 {
			lpgm = true
		}
		if len(c.data) >= 3 && c.data[1] == 0x40|0x2b && c.data[2] == 2 {
			polling = true
		}
	}
	if !lpgm || !polling {
		t.Errorf("on waking: low power mode rewritten %v, polling rate %v", lpgm, polling)
	}
}

// post_deploy stores the settings on an Aerox 9 when asked to, and only
// then, by cable and through its dongle (0x40 tunnels to the mouse).
func TestAerox9PostDeployStores(t *testing.T) {
	data := os.Getenv("GG_LINUX_DATA")
	if data == "" {
		t.Skip("GG_LINUX_DATA not set")
	}
	tr := &recordingTransport{}
	rt, err := New(filepath.Join(data, "engine", "deviceSpecifications"), filepath.Join(data, "engine"), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uint32]string{0x10381858: "\x00\x51\x00", 0x1038185a: "\x00\x11\x00"} {
		d, err := rt.Device(id)
		if err != nil {
			t.Fatal(err)
		}
		tr.sent = nil
		if err := d.PostDeploy(false); err != nil || len(tr.sent) != 0 {
			t.Errorf("%s, not storing: sent %v (%v)", d.Name, tr.sent, err)
		}
		if err := d.PostDeploy(true); err != nil || len(tr.sent) != 1 || string(tr.sent[0].data) != want {
			t.Errorf("%s, storing: sent %v (%v), want % x", d.Name, tr.sent, err, want)
		}
	}
}

// The Apex Pro (2024) redefines the lighting structs (113 zones, with the
// OLED's media key) after its base embedded the 112-zone ones in
// lighting_config; the configuration's lighting must use the new ones.
func TestRedefinedStructs(t *testing.T) {
	data := os.Getenv("GG_LINUX_DATA")
	if data == "" {
		t.Skip("GG_LINUX_DATA not set")
	}
	rt, err := New(filepath.Join(data, "engine", "deviceSpecifications"), filepath.Join(data, "engine"), nullTransport{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := rt.Device(0x10381640) // Apex Pro (2024)
	if err != nil {
		t.Fatal(err)
	}
	field := func(st *Struct, name string) *Field {
		for _, f := range st.Outgoing.Fields {
			if f.Name == name {
				return f
			}
		}
		t.Fatalf("%s has no field %s", st.Name, name)
		return nil
	}
	lc := d.Struct("lighting_config")
	fg := field(lc, "foundation_graphics").nested
	if fg != d.Struct("libsteel_foundation_graphics_struct") {
		t.Fatal("lighting_config embeds an old libsteel_foundation_graphics_struct")
	}
	g := field(fg, "graphics").nested
	if g != d.Struct("libsteel_foundation_graphic") {
		t.Fatal("libsteel_foundation_graphics_struct embeds an old libsteel_foundation_graphic")
	}
	if r := field(g, "num_assigned_codes").Range; r == nil || r[1] != 113 {
		t.Errorf("num_assigned_codes range %v, want up to 113", r)
	}
}

// Which real specs get the settle after a mappings file commit: the macho
// keyboards (the Apex Pro (2024) among them), not a mouse like the Rival 500.
func TestFileCommitHoldInRealSpecs(t *testing.T) {
	data := os.Getenv("GG_LINUX_DATA")
	if data == "" {
		t.Skip("GG_LINUX_DATA not set")
	}
	rt, err := New(filepath.Join(data, "engine", "deviceSpecifications"), filepath.Join(data, "engine"), nullTransport{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, id := range rt.KnownIDs() {
		d, err := rt.Device(id)
		if err != nil {
			continue
		}
		if a := d.Api("mappings"); a != nil && a.HoldAfterWriteMs == int(fileCommitSettle/time.Millisecond) {
			held = append(held, d.Name)
		}
	}
	sort.Strings(held)
	t.Logf("%d devices hold after mappings: %s", len(held), strings.Join(held, " "))
	apex, err := rt.Device(0x10381640)
	if err != nil {
		t.Fatal(err)
	}
	if got := apex.Api("mappings").HoldAfterWriteMs; got != 200 {
		t.Errorf("Apex Pro (2024) mappings hold %d ms, want 200", got)
	}
	if rival, err := rt.Device(0x1038170e); err == nil {
		if a := rival.Api("mappings"); a != nil && a.HoldAfterWriteMs != 0 {
			t.Errorf("Rival 500 mappings hold %d ms, want 0", a.HoldAfterWriteMs)
		}
	}
}
