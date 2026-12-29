package engine

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"ggl/internal/devicert"
	"ggl/internal/events"
	"ggl/internal/store"

	_ "modernc.org/sqlite"
)

func guid(last byte, fill byte) []any {
	b := make([]any, 16)
	for i := range b {
		b[i] = float64(fill)
	}
	b[15] = float64(last)
	return b
}

func guidSettings(g []any) string {
	b, _ := json.Marshal(map[string]any{"guid": map[string]any{"bytes": g}})
	return string(b)
}

func guidHex(g []any) string {
	b := make([]byte, len(g))
	for i, x := range g {
		b[i] = byte(x.(float64))
	}
	return hex.EncodeToString(b)
}

func slot(name string, g []any) onboardProfile {
	var c []any
	for _, x := range []byte(name) {
		c = append(c, int64(x))
	}
	return parseOnboardProfile(map[string]any{
		"name": map[string]any{"characters": append(c, int64(0), int64(0))},
		"guid": map[string]any{"bytes": g},
	})
}

// defaultGUID stands for the guid in a device's default settings: every
// configuration ggd made from them carried it.
var defaultGUID = func() []any { g := guid(0, 0); g[0] = float64(0x26); return g }()

// The user's Apex Pro Gen 3: seven configurations imported from Windows
// GG for a keyboard with five slots. The slots get the configurations
// with their guids; Main and WOW-Auto stay plain configurations.
func TestMatchOnboard(t *testing.T) {
	ff := guid(0xff, 0xff)
	cfgs := []*config{
		{ID: "main", Name: "Main", Settings: guidSettings(guid(1, 0))},
		{ID: "set1", Name: "Set 1", Settings: guidSettings(ff)},
		{ID: "set3", Name: "Set 3", Settings: guidSettings(guid(3, 0x48))},
		{ID: "set4", Name: "Set 4", Settings: guidSettings(guid(4, 0xee))},
		{ID: "set5", Name: "Set 5", Settings: guidSettings(guid(5, 0xd7))},
		{ID: "wowauto", Name: "WOW-Auto", Settings: guidSettings(guid(2, 0))},
		{ID: "wow", Name: "Wow", Settings: guidSettings(guid(2, 0x0e))},
	}
	slots := []onboardProfile{slot("Main 2", ff), slot("WOW", guid(2, 0x0e)), slot("Set 3", guid(3, 0x48)),
		slot("Set 4", guid(4, 0xee)), slot("Set 5", guid(5, 0xd7))}
	if slots[0].name != "Main 2" {
		t.Fatalf("slot name %q", slots[0].name)
	}
	ids, missing := matchOnboard(slots, cfgs, nil, nil)
	if want := []string{"set1", "wow", "set3", "set4", "set5"}; !reflect.DeepEqual(ids, want) || len(missing) != 0 {
		t.Fatalf("slots %v missing %v, want %v", ids, missing, want)
	}

	// No configuration has the guid: the slot is missing (imported); a
	// slot without a guid is left empty, not imported.
	slots[3] = slot("Other PC", guid(9, 9))
	slots[4] = onboardProfile{name: "broken"}
	ids, missing = matchOnboard(slots, cfgs, nil, nil)
	if want := []string{"set1", "wow", "set3", "", ""}; !reflect.DeepEqual(ids, want) || !reflect.DeepEqual(missing, []int{3}) {
		t.Fatalf("slots %v missing %v, want %v and [3]", ids, missing, want)
	}
}

// An all-zero guid is a blank profile: it names no configuration, even
// one whose guid is zero too, and the slot is not imported.
func TestMatchOnboardEmptyGUID(t *testing.T) {
	zero := guid(0, 0)
	cfgs := []*config{{ID: "zero", Settings: guidSettings(zero)}, {ID: "x", Settings: guidSettings(guid(7, 7))}}
	ids, missing := matchOnboard([]onboardProfile{slot("Blank", zero), slot("X", guid(7, 7))}, cfgs, nil, nil)
	if want := []string{"", "x"}; !reflect.DeepEqual(ids, want) || len(missing) != 0 {
		t.Fatalf("slots %v missing %v, want %v and none", ids, missing, want)
	}
}

// The device's default guid and guids several configurations or slots
// share name no configuration: the slot is imported once instead of
// marking whichever configuration comes first.
func TestMatchOnboardSharedGUID(t *testing.T) {
	ff := guid(0xff, 0xff)
	cfgs := []*config{
		{ID: "made1", Name: "Made by ggd", Settings: guidSettings(defaultGUID)},
		{ID: "made2", Name: "Another", Settings: guidSettings(defaultGUID)},
		{ID: "lone", Name: "Lone default", Settings: guidSettings(defaultGUID)},
		{ID: "set1", Name: "Set 1", Settings: guidSettings(ff)},
		{ID: "copy", Name: "Copy of Set 1", Settings: guidSettings(ff)},
		{ID: "twice", Name: "On two slots", Settings: guidSettings(guid(8, 8))},
	}
	slots := []onboardProfile{slot("A", defaultGUID), slot("B", ff), slot("C", guid(8, 8)), slot("D", guid(8, 8))}
	def := settingsGUID(map[string]any{"guid": map[string]any{"bytes": defaultGUID}})
	ids, missing := matchOnboard(slots, cfgs, nil, def)
	if want := []string{"", "", "", ""}; !reflect.DeepEqual(ids, want) || !reflect.DeepEqual(missing, []int{0, 1, 2, 3}) {
		t.Fatalf("slots %v missing %v, want %v and all", ids, missing, want)
	}

	// A configuration made for one of those slots keeps it while the slot
	// carries the guid it had, whatever configurations carry.
	prev := []onboardSlot{{"made1", guidHex(defaultGUID)}, {"copy", guidHex(ff)}, {"gone", guidHex(guid(8, 8))}, {"twice", guidHex(ff)}}
	ids, missing = matchOnboard(slots, cfgs, prev, def)
	if want := []string{"made1", "copy", "", ""}; !reflect.DeepEqual(ids, want) || !reflect.DeepEqual(missing, []int{2, 3}) {
		t.Fatalf("slots %v missing %v, want %v and [2 3]", ids, missing, want)
	}

	// A guid on one slot and one configuration matches, ahead of nothing
	// remembered for a slot whose guid changed (GG deployed to it).
	slots[3] = slot("D", guid(6, 6))
	cfgs = append(cfgs, &config{ID: "six", Settings: guidSettings(guid(6, 6))})
	ids, _ = matchOnboard(slots, cfgs, prev, def)
	if ids[2] != "twice" || ids[3] != "six" {
		t.Fatalf("slots %v, want twice and six on slots 3 and 4", ids)
	}
}

func newOnboardTestEngine(t *testing.T) *Engine {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	defaults, _ := json.Marshal(map[string]any{"guid": map[string]any{"bytes": defaultGUID}, "brightness": map[string]any{"value": 8}})
	for _, q := range []string{
		`CREATE TABLE devices (id INTEGER PRIMARY KEY, product_id INTEGER, name TEXT, full_name TEXT, type INTEGER DEFAULT 0,
			settings TEXT, undeployedsettings TEXT DEFAULT '{}', hidden INTEGER DEFAULT 0, about_page_disabled INTEGER DEFAULT 0,
			persist_changes INTEGER DEFAULT 0, deployment_disabled INTEGER DEFAULT 0, hide_device_card INTEGER DEFAULT 0,
			has_onboard_macros INTEGER DEFAULT 0, model_type_id INTEGER DEFAULT 0, global_device_settings TEXT DEFAULT '{}')`,
		`CREATE TABLE configurations (id UUID PRIMARY KEY UNIQUE, device_id INTEGER NOT NULL, name TEXT, settings TEXT,
			active INTEGER DEFAULT '0' NOT NULL, user_id INTEGER NOT NULL, mutable INTEGER DEFAULT '1' NOT NULL,
			last_deployed integer default (0) not null, undeployedsettings TEXT DEFAULT "{}" NOT NULL, cloud_last_updated_at string DEFAULT "",
			is_deleted integer default (0) not null, on_deploy_sse_command_id UUID DEFAULT 0, config_page_modal_localization_key TEXT NOT NULL DEFAULT '',
			extra_properties TEXT NOT NULL DEFAULT '{}', sync_config INT DEFAULT 0, is_quickset_auto_deletion_ok INTEGER NOT NULL DEFAULT(0),
			quickset_auto_created_for_profile TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE bindings (id INTEGER PRIMARY KEY, type TEXT NOT NULL default '', config_id UUID NOT NULL, macro_id UUID default(0),
			trigger_data TEXT NOT NULL default '{}', sse_command_id UUID default(0), transparent_macro_data TEXT NOT NULL default '',
			playback_options_data TEXT NOT NULL DEFAULT '{}', is_passthrough INTEGER NOT NULL DEFAULT 0, os_macro_type TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO devices (id, product_id, name, full_name, settings) VALUES (328, 5696, 'apex_pro_2024', 'Apex Pro', '` + string(defaults) + `'),
			(82, 5902, 'rival_500', 'Rival 500', '{"dpi":{"value":800}}')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "engine.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &Engine{db: db, state: st, rt: &devicert.Runtime{}, broadcast: func(string, any) {}, hub: events.NewHub("test", "")}
}

func configGUID(t *testing.T, c *config) []byte {
	t.Helper()
	g := settingsGUID(c.settingsMap())
	if g == nil {
		t.Fatalf("%s has no guid: %s", c.Name, c.Settings)
	}
	return g
}

// Every configuration ggd makes gets a guid of its own: before, those made
// from the device defaults, and copies GG sent, all carried the same one.
func TestCreateConfigOwnGUID(t *testing.T) {
	e := newOnboardTestEngine(t)
	def := settingsGUID(map[string]any{"guid": map[string]any{"bytes": defaultGUID}})
	a, err := e.createConfig(328, "Default", "", "", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.createConfig(328, "Copy of Default", a.Settings, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.createConfig(328, "Blank", "{}", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, x := range []*config{a, b, c} {
		g := configGUID(t, x)
		if emptyGUID(g) || bytes.Equal(g, def) || g[6]>>4 != 4 || g[8]>>6 != 2 || seen[string(g)] {
			t.Fatalf("%s guid %x: want a new random one (default %x)", x.Name, g, def)
		}
		seen[string(g)] = true
	}
	if m := b.settingsMap(); m["brightness"] == nil {
		t.Fatalf("copy lost its settings: %s", b.Settings)
	}
	// Settings without a guid don't get one.
	m, err := e.createConfig(82, "Mouse", "", "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.settingsMap()["guid"]; ok {
		t.Fatalf("mouse configuration got a guid: %s", m.Settings)
	}
}

func insertConfig(t *testing.T, e *Engine, id, name string, g []any) {
	t.Helper()
	if _, err := e.db.Exec(`INSERT INTO configurations (id, device_id, name, settings, user_id) VALUES (?, 328, ?, ?, 0)`, id, name, guidSettings(g)); err != nil {
		t.Fatal(err)
	}
}

func countConfigs(t *testing.T, e *Engine) int {
	t.Helper()
	cfgs, err := e.configsForDevice(328)
	if err != nil {
		t.Fatal(err)
	}
	return len(cfgs)
}

// Reading the slots twice imports each unknown profile once, under a new
// guid, and never puts a configuration ggd made from the defaults on a
// slot that carries the default guid.
func TestAssignOnboardSlots(t *testing.T) {
	e := newOnboardTestEngine(t)
	insertConfig(t, e, "made1", "Default", defaultGUID)
	insertConfig(t, e, "made2", "Gaming", defaultGUID)
	insertConfig(t, e, "own", "Own", guid(4, 0x44))
	cat, err := e.catalogByID(328)
	if err != nil {
		t.Fatal(err)
	}
	slots := []onboardProfile{slot("Factory", defaultGUID), slot("", guid(0, 0)), slot("Other PC", guid(9, 0x99)), slot("Own", guid(4, 0x44))}
	ids, err := e.assignOnboardSlots(cat, slots)
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] == "" || ids[0] == "made1" || ids[0] == "made2" || ids[1] != "" || ids[2] == "" || ids[3] != "own" {
		t.Fatalf("slots %v", ids)
	}
	if n := countConfigs(t, e); n != 5 {
		t.Fatalf("%d configurations, want 5 (2 imported)", n)
	}
	for _, i := range []int{0, 2} {
		c, err := e.configByID(ids[i])
		if err != nil {
			t.Fatal(err)
		}
		if g := configGUID(t, c); bytes.Equal(g, slots[i].guid) || emptyGUID(g) || c.OnboardProfileSlot != i {
			t.Fatalf("imported %s: guid %x slot %d (slot guid %x)", c.Name, g, c.OnboardProfileSlot, slots[i].guid)
		}
	}
	again, err := e.assignOnboardSlots(cat, slots)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, ids) || countConfigs(t, e) != 5 {
		t.Fatalf("second read: slots %v (first %v), %d configurations", again, ids, countConfigs(t, e))
	}
	for _, id := range []string{"made1", "made2"} {
		if c, _ := e.configByID(id); c.OnboardProfileSlot != -1 {
			t.Fatalf("%s is on slot %d", id, c.OnboardProfileSlot)
		}
	}
}

// Reads at the same time (two interfaces getting ready) import each slot
// once.
func TestAssignOnboardSlotsConcurrent(t *testing.T) {
	for round := 0; round < 10; round++ {
		e := newOnboardTestEngine(t)
		cat, err := e.catalogByID(328)
		if err != nil {
			t.Fatal(err)
		}
		slots := []onboardProfile{slot("1", guid(1, 0)), slot("2", guid(2, 0)), slot("3", guid(3, 0)), slot("4", guid(4, 0)), slot("5", guid(5, 0))}
		const readers = 6
		got := make([][]string, readers)
		var wg sync.WaitGroup
		for r := range readers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ids, err := e.assignOnboardSlots(cat, slots)
				if err != nil {
					t.Error(err)
				}
				got[r] = ids
			}()
		}
		wg.Wait()
		if n := countConfigs(t, e); n != len(slots) {
			t.Fatalf("round %d: %d configurations for %d slots", round, n, len(slots))
		}
		for r := range got {
			if !reflect.DeepEqual(got[r], got[0]) {
				t.Fatalf("round %d: readers disagree: %v and %v", round, got[0], got[r])
			}
		}
	}
}

// Configurations report their slot to GG (onboard_profile_slot), -1 for
// those on none; before, every configuration said 0, so GG listed them
// all as onboard profiles.
func TestOnboardProfileSlot(t *testing.T) {
	e := newOnboardTestEngine(t)
	insertConfig(t, e, "main", "Main", guid(1, 0))
	insertConfig(t, e, "wow", "Wow", guid(2, 0))
	insertConfig(t, e, "set3", "Set 3", guid(3, 0))
	if _, err := e.db.Exec(`INSERT INTO configurations (id, device_id, name, settings, user_id) VALUES ('mouse', 82, 'Mouse', '{}', 0)`); err != nil {
		t.Fatal(err)
	}
	e.state.Set(onboardStateKey(328), []onboardSlot{{}, {Config: "wow"}, {Config: "set3"}})
	cfgs, err := e.configsForDevice(328)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, c := range cfgs {
		got[c.ID] = c.OnboardProfileSlot
	}
	if want := map[string]int{"main": -1, "wow": 1, "set3": 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("slots %v, want %v", got, want)
	}
	if c, err := e.configByID("mouse"); err != nil || c.OnboardProfileSlot != -1 {
		t.Fatalf("mouse configuration slot %v %v, want -1", c, err)
	}
	b, _ := json.Marshal(cfgs[0])
	var m map[string]any
	json.Unmarshal(b, &m)
	if m["onboard_profile_slot"] != float64(-1) {
		t.Fatalf("JSON %s", b)
	}
}
