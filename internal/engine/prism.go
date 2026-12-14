package engine

import (
	"log/slog"
	"strings"
	"sync"
	"time"

	"ggl/internal/devicert"
	"ggl/internal/hid"
)

// PrismSync (GG's Prism lighting) drives the lights of supporting devices
// frame by frame. The prism service renders the frames; Engine tells it
// which devices can take them (from their specs) and writes the frames.

// PrismDevice is a connected device PrismSync can light.
type PrismDevice struct {
	ID        int // the device's Engine id
	ProductID uint32
	Type      int
	Name      string
	FullName  string
	Data      *devicert.PrismData
	GameSense *devicert.GameSenseInfo // nil without GameSense lighting
}

type prismState struct {
	mu      sync.Mutex
	data    map[uint32]*devicert.PrismData // by physical product
	gs      map[uint32]*devicert.GameSenseInfo
	changed []func()
	// lit are the devices (by Engine id) PrismSync lights now: their
	// configuration's lighting animations wait until it gives them back.
	lit map[int]bool
	// others are the devices another program (OpenRGB) has open, by
	// Engine id: what it is and when that was last looked at.
	others map[int]otherApp
}

// otherApp is another program found holding a device's hidraw nodes.
type otherApp struct {
	name    string // "" for none
	checked time.Time
}

// rgbApp picks, from the programs holding a device's hidraw nodes, a
// lighting program GG steps aside for: OpenRGB or SignalRGB, which keep
// open each device they control. Others that hold devices (Wine's device
// host for any Wine program or Proton game, Steam) don't count.
func rgbApp(holders []string) string {
	for _, h := range holders {
		switch l := strings.ToLower(h); {
		case strings.HasPrefix(l, "openrgb"):
			return "OpenRGB"
		case strings.HasPrefix(l, "signalrgb"):
			return "SignalRGB"
		}
	}
	return ""
}

// otherLighting names the lighting program that has a device open besides
// ggd (see rgbApp), such as OpenRGB, which keeps open each device it
// controls; "" for none.
// GG leaves the lighting of such a device to it, as the Windows GG does:
// PrismSync's frames (refreshed every couple of seconds) and the
// configuration's colour animations would write over its colours, and
// the LEDs would blink between the two.
func (e *Engine) otherLighting(l *liveDevice) string {
	if e.hid == nil {
		return ""
	}
	ps := &e.prism
	ps.mu.Lock()
	o, ok := ps.others[l.dbID]
	ps.mu.Unlock()
	if ok && time.Since(o.checked) < 2*time.Second {
		return o.name
	}
	var paths []string
	for _, d := range l.decls() {
		for _, n := range e.hid.Devices(d.ID) {
			paths = append(paths, n.Path)
		}
	}
	name := rgbApp(hid.Holders(paths))
	ps.mu.Lock()
	if ps.others == nil {
		ps.others = map[int]otherApp{}
	}
	ps.others[l.dbID] = otherApp{name: name, checked: time.Now()}
	ps.mu.Unlock()
	if name != o.name {
		if name != "" {
			slog.Info("prism: another program has the device; its lighting is left to it", "device", l.cat.Name, "program", name)
		} else if ok {
			slog.Info("prism: the other program let go of the device; GG lights it again", "device", l.cat.Name, "program", o.name)
		}
	}
	return name
}

// prismLit reports whether PrismSync lights a device now.
func (e *Engine) prismLit(id int) bool {
	e.prism.mu.Lock()
	defer e.prism.mu.Unlock()
	return e.prism.lit[id]
}

// setPrismLit records whether PrismSync lights a device, and reports
// whether that changed.
func (e *Engine) setPrismLit(id int, on bool) bool {
	ps := &e.prism
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.lit[id] == on {
		return false
	}
	if ps.lit == nil {
		ps.lit = map[int]bool{}
	}
	if on {
		ps.lit[id] = true
	} else {
		delete(ps.lit, id)
	}
	return true
}

// prismDecl is the physical interface of a device that takes PrismSync
// frames.
func (l *liveDevice) prismDecl() *devicert.Decl {
	l.mu.Lock()
	w := l.wiredLocked()
	l.mu.Unlock()
	if w != nil && w.SupportsPrismSync {
		return w
	}
	for _, d := range l.decls() {
		if d.SupportsPrismSync {
			return d
		}
	}
	return nil
}

// PrismSyncDevices lists the connected devices PrismSync can light.
func (e *Engine) PrismSyncDevices() []PrismDevice {
	e.mu.Lock()
	lives := make([]*liveDevice, 0, len(e.live))
	for _, l := range e.live {
		lives = append(lives, l)
	}
	e.mu.Unlock()
	var out []PrismDevice
	for _, l := range lives {
		l.mu.Lock()
		ready := l.ready
		l.mu.Unlock()
		d := l.prismDecl()
		if !ready || d == nil {
			continue
		}
		p := e.prismData(d)
		// PrismSync V2 lights only the devices SteelSeries whitelisted for
		// it, as the Windows Engine does by default.
		if p == nil || !p.Whitelisted || len(p.Zones) == 0 {
			continue
		}
		out = append(out, PrismDevice{ID: l.dbID, ProductID: d.ID, Type: l.cat.Type, Name: l.cat.Name, FullName: l.cat.FullName, Data: p,
			GameSense: e.gameSenseInfo(d)})
	}
	return out
}

// gameSenseInfo reads (once per product) how GameSense lights a device.
func (e *Engine) gameSenseInfo(d *devicert.Decl) *devicert.GameSenseInfo {
	ps := &e.prism
	ps.mu.Lock()
	info, ok := ps.gs[d.ID]
	ps.mu.Unlock()
	if ok {
		return info
	}
	info, err := d.GameSense()
	if err != nil {
		slog.Warn("gamesense zones", "spec", d.Name, "err", err)
	}
	if info != nil && len(info.Zones) == 0 {
		info = nil
	}
	ps.mu.Lock()
	if ps.gs == nil {
		ps.gs = map[uint32]*devicert.GameSenseInfo{}
	}
	ps.gs[d.ID] = info
	ps.mu.Unlock()
	return info
}

// prismData reads (once per connection) how a device takes frames.
func (e *Engine) prismData(d *devicert.Decl) *devicert.PrismData {
	ps := &e.prism
	ps.mu.Lock()
	p, ok := ps.data[d.ID]
	ps.mu.Unlock()
	if ok {
		return p
	}
	p, err := d.PrismData()
	if err != nil {
		slog.Warn("prism sync data", "spec", d.Name, "err", err)
		p = nil
	}
	ps.mu.Lock()
	if ps.data == nil {
		ps.data = map[uint32]*devicert.PrismData{}
	}
	ps.data[d.ID] = p
	ps.mu.Unlock()
	return p
}

// PrismWrite sends a frame to a device. Frames wait while a configuration
// is being written, as the Windows Engine pauses PrismSync then.
func (e *Engine) PrismWrite(id int, writes []devicert.PrismWrite) error {
	l := e.liveByID(id)
	if l == nil {
		return nil
	}
	d := l.prismDecl()
	if d == nil {
		return nil
	}
	e.mu.Lock()
	busy := e.deploying[d.ID] > 0
	e.mu.Unlock()
	l.mu.Lock()
	away := l.awayLocked()
	l.mu.Unlock()
	if busy || away {
		// A wireless device asleep takes frames again once it wakes.
		return nil
	}
	if e.otherLighting(l) != "" {
		for _, x := range l.decls() {
			e.sequencer.StopColors(x.ID)
		}
		return nil
	}
	if e.setPrismLit(id, true) {
		// The configuration's colour animations would write over the
		// frames (the LEDs flicker between the two): PrismSync has the
		// lighting until it gives it back (PrismRelease).
		for _, x := range l.decls() {
			e.sequencer.StopColors(x.ID)
		}
	}
	return d.WritePrism(writes)
}

// PrismRelease gives a device its own lighting back when PrismSync stops
// lighting it: the configuration GG manages is written again, then the
// spec resets the lighting PrismSync overrode.
func (e *Engine) PrismRelease(id int) {
	e.setPrismLit(id, false)
	l := e.liveByID(id)
	if l == nil {
		return
	}
	if cfg, err := e.activeConfig(l.dbID); err == nil && e.managed(l.dbID) {
		if err := e.deploy(l, cfg.settingsMap(), true, false); err != nil {
			slog.Warn("redeploy after prism sync", "device", l.cat.Name, "err", err)
		}
	}
	if d := l.prismDecl(); d != nil && d.HasFunction("prism-sync-post-redeploy") {
		if _, err := d.Call("prism-sync-post-redeploy"); err != nil {
			slog.Debug("prism-sync-post-redeploy", "spec", d.Name, "err", err)
		}
	}
}

// OnPrismDevicesChanged runs fn when devices PrismSync may light connect
// or disconnect.
func (e *Engine) OnPrismDevicesChanged(fn func()) {
	e.prism.mu.Lock()
	e.prism.changed = append(e.prism.changed, fn)
	e.prism.mu.Unlock()
}

// refreshPrismData reads a device's PrismSync and GameSense layouts again
// (after a region change) and has Prism take them up.
func (e *Engine) refreshPrismData(l *liveDevice) {
	ps := &e.prism
	ps.mu.Lock()
	for _, d := range l.decls() {
		delete(ps.data, d.ID)
		delete(ps.gs, d.ID)
	}
	ps.mu.Unlock()
	slog.Info("prism: device layout read again", "device", l.cat.Name)
	e.prismDevicesChanged(nil)
}

func (e *Engine) prismDevicesChanged(gone []uint32) {
	ps := &e.prism
	ps.mu.Lock()
	for _, id := range gone {
		delete(ps.data, id)
	}
	fns := ps.changed
	ps.mu.Unlock()
	for _, fn := range fns {
		go fn()
	}
	go e.rewatchPrismInput()
	go e.rewatchSoft()
}

// PrismInput is input PrismSync's reactive and idle layers follow: the
// keys a SteelSeries keyboard reports newly pressed (HID usages), or
// none for other activity (a mouse moving).
type PrismInput struct {
	DeviceID int
	Pressed  []uint8
}

type prismInputState struct {
	mu     sync.Mutex
	fn     func(PrismInput)
	remove []func()
}

// WatchPrismInput follows the keyboards' and mice's input for PrismSync
// (fn nil stops). Only SteelSeries devices are watched, and only while
// PrismSync asks: keys go straight to the lighting and nowhere else.
func (e *Engine) WatchPrismInput(fn func(PrismInput)) {
	st := &e.prismInput
	st.mu.Lock()
	st.fn = fn
	st.mu.Unlock()
	e.rewatchPrismInput()
}

// rewatchPrismInput (re)subscribes to the input of connected devices.
func (e *Engine) rewatchPrismInput() {
	st := &e.prismInput
	st.mu.Lock()
	for _, r := range st.remove {
		r()
	}
	st.remove = nil
	fn := st.fn
	st.mu.Unlock()
	if fn == nil {
		return
	}
	e.mu.Lock()
	lives := make([]*liveDevice, 0, len(e.live))
	for _, l := range e.live {
		lives = append(lives, l)
	}
	e.mu.Unlock()
	var removers []func()
	for _, l := range lives {
		for _, d := range l.decls() {
			for _, node := range e.hid.Devices(d.ID) {
				desc := node.Desc
				mouseIDs := map[uint8]bool{}
				for _, c := range desc.Collections {
					if c.UsagePage == 1 && c.Usage == 2 {
						mouseIDs[0] = len(desc.Collections) == 1
						for _, id := range c.ReportIDs {
							mouseIDs[id] = true
						}
					}
				}
				if len(desc.Keys) == 0 && len(mouseIDs) == 0 {
					continue
				}
				id := l.dbID
				var held map[uint8]bool
				removers = append(removers, node.Listen(func(r []byte) {
					if len(r) == 0 {
						return
					}
					if mouseIDs[r[0]] {
						fn(PrismInput{DeviceID: id})
						return
					}
					if len(desc.Keys) == 0 {
						return
					}
					keys := desc.PressedKeys(r)
					now := map[uint8]bool{}
					var pressed []uint8
					for _, k := range keys {
						now[k] = true
						if !held[k] {
							pressed = append(pressed, k)
						}
					}
					if keyReport(desc, r[0]) {
						held = now
						fn(PrismInput{DeviceID: id, Pressed: pressed})
					}
				}))
			}
		}
	}
	st.mu.Lock()
	st.remove = removers
	st.mu.Unlock()
}

// keyReport reports whether a report ID carries keys.
func keyReport(desc hid.Descriptor, id uint8) bool {
	for _, f := range desc.Keys {
		if f.ReportID == id {
			return true
		}
	}
	return false
}
