package engine

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"

	"ggl/internal/devicert"
)

// Onboard profiles: keyboards that declare (support-onboard-profiles) (the
// Apex 7 and Apex Pro families, the Aeon Pro) keep a fixed number of
// profiles in their own memory and switch between them with a key. The
// Engine reads them at connect with the spec's (get_onboard_configs) and
// ties each slot to a configuration. A configuration on a slot reports its
// slot as onboard_profile_slot; GG's configuration page lists those as the
// device's onboard profiles, in slot order, and every other configuration
// (-1) as a plain one, kept on the computer. Only as many configurations
// as the device has slots are onboard: configurations without a slot are
// never removed.
//
// A slot is tied to a configuration by the guid the profile carries (the
// spec writes the configuration's guid into the profile it deploys), but
// only when that guid names one configuration: an empty guid, the guid in
// the device's default settings (every configuration made from them
// carried it) or one that several configurations or slots share says
// nothing about which configuration a slot holds. ggd also remembers the
// guid each slot had when it was last read, so a slot it imported keeps
// its configuration while the slot is unchanged.

// onboardSlot is what ggd keeps about one slot between runs.
type onboardSlot struct {
	Config string `json:"config"`         // configuration id, "" for none
	GUID   string `json:"guid,omitempty"` // the slot's guid when read, hex
}

func onboardStateKey(deviceID int) string { return "onboardSlots." + strconv.Itoa(deviceID) }

// onboardProfile is one slot as the device reports it.
type onboardProfile struct {
	name     string
	guid     []byte
	settings map[string]any
}

func parseOnboardProfile(s map[string]any) onboardProfile {
	p := onboardProfile{settings: s}
	if n, ok := s["name"].(map[string]any); ok {
		b := byteList(n["characters"])
		if i := bytes.IndexByte(b, 0); i >= 0 {
			b = b[:i]
		}
		p.name = strings.TrimSpace(string(b))
	}
	p.guid = settingsGUID(s)
	return p
}

// settingsGUID is the guid a configuration's settings carry ({guid:
// {bytes: [16]}}), nil when there is none.
func settingsGUID(s map[string]any) []byte {
	g, ok := s["guid"].(map[string]any)
	if !ok {
		return nil
	}
	b := byteList(g["bytes"])
	if len(b) != 16 {
		return nil
	}
	return b
}

func byteList(v any) []byte {
	l, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]byte, 0, len(l))
	for _, x := range l {
		n, ok := number(x)
		if !ok {
			return nil
		}
		out = append(out, byte(n))
	}
	return out
}

// emptyGUID reports a missing or all-zero guid: a blank profile.
func emptyGUID(g []byte) bool {
	return len(g) != 16 || !slices.ContainsFunc(g, func(b byte) bool { return b != 0 })
}

// newGUID is a random (version 4) guid in the byte order GG's specs use
// (gen-uuid-bytes, uuid-string->bytes). Its version and variant bits make
// bytes 6 and 8 non-zero, so it is never empty and never looks like the
// guids of a keyboard's factory profiles (zeros but for the slot number in
// the last byte).
func newGUID() []byte {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return b
}

// withNewGUID gives settings that carry a guid a new one. ggd made
// configurations from the device's default settings and from copies GG
// sends, so they all carried the same guid; a configuration's guid must be
// its own for an onboard slot to name it.
func withNewGUID(settings string) string {
	m := map[string]any{}
	if json.Unmarshal([]byte(settings), &m) != nil {
		return settings
	}
	g, ok := m["guid"].(map[string]any)
	if !ok {
		return settings
	}
	b := newGUID()
	l := make([]int, len(b))
	for i, x := range b {
		l[i] = int(x)
	}
	g["bytes"] = l
	out, err := json.Marshal(m)
	if err != nil {
		return settings
	}
	return string(out)
}

// matchOnboard gives each slot a configuration, without the device. A slot
// keeps the configuration it had last time while it still carries the guid
// it had then (prev). Otherwise it gets the one configuration whose guid
// it carries; guids that are empty, equal to the device's default
// (defaultGUID) or shared by several configurations or several slots name
// no configuration. Slots left without one are returned in missing (their
// id is ""), to be imported; a slot with an empty guid is blank and is
// neither. A configuration holds at most one slot.
func matchOnboard(slots []onboardProfile, cfgs []*config, prev []onboardSlot, defaultGUID []byte) (ids []string, missing []int) {
	live := map[string]bool{}
	owner := map[string]string{} // guid -> the one configuration carrying it
	shared := map[string]bool{}
	for _, c := range cfgs {
		live[c.ID] = true
		g := settingsGUID(c.settingsMap())
		if emptyGUID(g) || bytes.Equal(g, defaultGUID) {
			continue
		}
		k := hex.EncodeToString(g)
		if _, dup := owner[k]; dup {
			shared[k] = true
		}
		owner[k] = c.ID
	}
	onSlots := map[string]int{}
	for _, s := range slots {
		onSlots[hex.EncodeToString(s.guid)]++
	}
	used := map[string]bool{}
	ids = make([]string, len(slots))
	for i, s := range slots {
		if i < len(prev) && !emptyGUID(s.guid) && live[prev[i].Config] && !used[prev[i].Config] &&
			prev[i].GUID == hex.EncodeToString(s.guid) {
			ids[i] = prev[i].Config
			used[ids[i]] = true
		}
	}
	for i, s := range slots {
		if ids[i] != "" || emptyGUID(s.guid) {
			continue
		}
		k := hex.EncodeToString(s.guid)
		if id := owner[k]; id != "" && !shared[k] && onSlots[k] == 1 && !bytes.Equal(s.guid, defaultGUID) && !used[id] {
			ids[i] = id
			used[id] = true
			continue
		}
		missing = append(missing, i)
	}
	return ids, missing
}

func (e *Engine) savedOnboardSlots(deviceID int) []onboardSlot {
	var s []onboardSlot
	if e.state != nil {
		e.state.Get(onboardStateKey(deviceID), &s)
	}
	return s
}

// onboardSlots is the configuration on each of a device's onboard slots,
// as last read from the device.
func (e *Engine) onboardSlots(deviceID int) []string {
	saved := e.savedOnboardSlots(deviceID)
	ids := make([]string, len(saved))
	for i, s := range saved {
		ids[i] = s.Config
	}
	return ids
}

// withOnboardSlot sets the slot a configuration is on, -1 for none.
func (e *Engine) withOnboardSlot(c *config) *config {
	c.OnboardProfileSlot = slices.Index(e.onboardSlots(c.DeviceID), c.ID)
	return c
}

// onboardLock serializes matching and importing a device's onboard slots:
// two reads at once (two interfaces getting ready, a reconnect) would both
// find a slot unmatched and import it twice.
func (e *Engine) onboardLock(deviceID int) *sync.Mutex {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.onboardMu == nil {
		e.onboardMu = map[int]*sync.Mutex{}
	}
	m := e.onboardMu[deviceID]
	if m == nil {
		m = &sync.Mutex{}
		e.onboardMu[deviceID] = m
	}
	return m
}

// readOnboardProfiles reads the device's onboard profiles and records
// which configuration each slot holds. Nothing is written to the device
// and no configuration is removed. If the read fails, the slots read last
// time are kept.
func (e *Engine) readOnboardProfiles(l *liveDevice, d *devicert.Decl) {
	if !d.SupportsOnboardProfiles {
		return
	}
	// The spec reads in a (pause-prism-sync-for-block): PrismSync frames
	// wait, as they do during a deploy. The read is not under the onboard
	// lock: it only waits for the device.
	resume := e.pausePrism(d)
	profiles, err := d.OnboardConfigs()
	resume()
	if err != nil {
		slog.Warn("read onboard profiles", "device", l.cat.Name, "err", err)
	}
	ids := e.onboardSlots(l.dbID)
	if len(profiles) > 0 {
		slots := make([]onboardProfile, len(profiles))
		for i, s := range profiles {
			slots[i] = parseOnboardProfile(s)
		}
		if ids, err = e.assignOnboardSlots(l.cat, slots); err != nil {
			slog.Warn("read onboard profiles", "device", l.cat.Name, "err", err)
			return
		}
	}
	// The spec's (get-onboard-profile-config): the device's profile key
	// switches GG's configuration too.
	for _, x := range l.decls() {
		for i, id := range ids {
			x.SetOnboardConfig(i, id)
		}
	}
}

// assignOnboardSlots ties the slots read from a device to its
// configurations, importing the profile of each slot no configuration
// matches (written on another computer, or never by GG) as a new one, as
// the Windows Engine does. It holds the device's onboard lock from reading
// the configurations to saving the slots, and touches only the database
// and ggd's state, never the device.
func (e *Engine) assignOnboardSlots(cat *catalogDevice, slots []onboardProfile) ([]string, error) {
	mu := e.onboardLock(cat.ID)
	mu.Lock()
	defer mu.Unlock()
	cfgs, err := e.configsForDevice(cat.ID)
	if err != nil {
		return nil, err
	}
	defaults := map[string]any{}
	json.Unmarshal([]byte(cat.Settings), &defaults)
	prev := e.savedOnboardSlots(cat.ID)
	ids, missing := matchOnboard(slots, cfgs, prev, settingsGUID(defaults))
	for _, i := range missing {
		c, err := e.importOnboardProfile(cat, i, slots[i])
		if err != nil {
			slog.Warn("import onboard profile", "device", cat.Name, "slot", i+1, "err", err)
			continue
		}
		slog.Info("imported onboard profile", "device", cat.Name, "slot", i+1, "config", c.Name)
		ids[i] = c.ID
	}
	byID := map[string]*config{}
	for _, c := range cfgs {
		byID[c.ID] = c
	}
	saved := make([]onboardSlot, len(ids))
	for i, id := range ids {
		saved[i] = onboardSlot{Config: id}
		if !emptyGUID(slots[i].guid) {
			saved[i].GUID = hex.EncodeToString(slots[i].guid)
		}
		if c := byID[id]; c != nil && slots[i].name != "" && slots[i].name != c.Name {
			// GG's name is the user's latest; the device gets it the next
			// time GG writes the profile.
			slog.Info("onboard profile name differs", "device", cat.Name, "slot", i+1, "device_name", slots[i].name, "config", c.Name)
		}
	}
	if !slices.Equal(prev, saved) {
		if e.state != nil {
			if err := e.state.Set(onboardStateKey(cat.ID), saved); err != nil {
				slog.Warn("save onboard profiles", "err", err)
			}
		}
		e.emit("reloadConfigs", map[string]any{"id": cat.ID})
	}
	slog.Info("onboard profiles", "device", cat.Name, "slots", len(ids), "configs", len(cfgs)+len(missing))
	return ids, nil
}

// importOnboardProfile makes a configuration of an onboard profile: the
// device's default settings with the profile's on top, under a guid of its
// own (createConfig). Onboard macros are left out (GG keeps macros in its
// own library).
func (e *Engine) importOnboardProfile(cat *catalogDevice, slot int, p onboardProfile) (*config, error) {
	settings := map[string]any{}
	json.Unmarshal([]byte(cat.Settings), &settings)
	for k, v := range p.settings {
		if k != "macro_data" {
			settings[k] = v
		}
	}
	b, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	name := p.name
	if name == "" {
		name = fmt.Sprintf("Onboard Profile %d", slot+1)
	}
	return e.createConfig(cat.ID, name, string(b), "", 0, 0)
}

// onboardSwitch follows the device's profile key: the configuration on the
// slot it switched to becomes the current one. The device already runs
// that profile, so nothing is written; values cached for the old profile
// no longer describe the device.
func (e *Engine) onboardSwitch(l *liveDevice, configID string) {
	if configID == "" {
		return
	}
	c, err := e.configByID(configID)
	if err != nil || c.DeviceID != l.dbID || c.IsDeleted != 0 {
		return
	}
	for _, d := range l.decls() {
		d.BustCache()
	}
	e.setCurrent(c)
	slog.Info("onboard profile switched", "device", l.cat.Name, "config", c.Name)
	e.emit("switchConfig", map[string]any{"deviceId": c.DeviceID, "configId": c.ID})
	e.emit("reloadConfigs", map[string]any{"id": c.DeviceID})
}
