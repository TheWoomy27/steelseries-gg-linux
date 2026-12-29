package devicert

import (
	"fmt"
	"sync"
	"time"

	"github.com/steelseries/golisp"
)

// Decl mirrors support.DeviceDeclaration.
type Decl struct {
	rt   *Runtime
	ID   uint32
	Name string

	UsagePage    uint16
	Usage        uint16
	InterfaceNum int

	HasSync       bool
	SyncUsagePage uint16
	SyncUsage     uint16
	SyncNum       int

	Env      *golisp.SymbolTableFrame
	Structs  map[string]*Struct
	Apis     map[string]*Api
	Init     *golisp.Data
	Shutdown *golisp.Data

	SupportsDirectWrite       bool
	SupportsSingleDirectWrite bool
	SupportsKeyBlink          bool
	SupportsPlayVibration     bool
	SupportsOnboardProfiles   bool
	SupportsPrismSync         bool
	PrismSyncV2Whitelisted    bool
	prismIO                   sync.Once
	prismTiming               *ioState
	PausePrismSyncOnDeploy    bool
	AlwaysWriteAllSettings    bool
	AllowDisablingDeployment  bool
	NotBootloader             bool
	HideInTaskbarContextMenu  bool
	DeviceCardApp             string
	BackgroundSoftwareID      string
	BackgroundSoftwareVersion string
	SequenceStepMs            int
	StartDelayMs              int

	CommandInterfaceEventType int64
	CommandInterfaceEventFunc *golisp.Data

	mu                 sync.Mutex
	cache              map[string]map[string]any // values the device took or reported
	wanted             map[string]map[string]any // values last written, taken or not
	blocked            bool
	firmwareSupported  *bool
	outputOnboardSchem int64
	onboardConfigs     map[int64]string // onboard profile slot -> configuration id
	syncDisabled       bool
	sequences          map[string]*Sequence

	ioMu       sync.Mutex // one chunk at a time, as DeviceLib's executor
	lastIO     time.Time  // when the last chunk went to the device
	quietUntil time.Time  // no chunk before this: an api's hold after write
}

// Api mirrors support.DeviceApi.
type Api struct {
	Name              string
	Env               *golisp.SymbolTableFrame
	Read              *ApiCommand
	Write             []*ApiCommand
	Let               *golisp.Data
	LetStar           bool
	OnReadSuccess     *golisp.Data
	OnWriteSuccess    *golisp.Data
	OnReadFailure     *golisp.Data
	OnWriteFailure    *golisp.Data
	Finally           *golisp.Data
	CacheExempt       bool
	MixesReadsWrites  bool
	HoldAfterWriteMs  int
	IsFirmwareUpdate  bool
	Unblockable       bool
	NoPreempt         bool
	ReadChunksSpecFn  *golisp.Data
	ReadbackErrByte   *[2]int64 // position, value
	SequenceTemplate  string
	SequenceName      string
	sequenceStartup   *golisp.Data
	sequenceShutdown  *golisp.Data
	derivedFrom       string
	declaredInDecl    *Decl
	readSpecifiersRaw *golisp.Data
}

// ApiCommand is one (api-read PROTOCOL ...) or (api-write PROTOCOL ...).
type ApiCommand struct {
	Protocol int64
	Groups   []*ChunkGroup
}

// ChunkGroup is a run of chunks, optionally repeated by (chunk-loop N ...).
type ChunkGroup struct {
	Chunks    []*Chunk
	LoopCount *golisp.Data
}

// Chunk is one (chunk TYPE SIZE code) / (read-chunk ...) / (write-chunk ...).
type Chunk struct {
	Type       int64
	Size       int64
	Code       *golisp.Data
	SetReadBit bool // read-chunk
	WriteOnly  bool // write-chunk
}

// Sequence is a lighting animation template bound to an api.
type Sequence struct {
	Api      string
	Template string
	Name     string
}

func (d *Decl) Struct(name string) *Struct {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Structs[name]
}

// relinkStructs points struct-typed fields at their struct's latest
// definition. A spec may redefine a struct after another embeds it: the
// Apex Pro (2024) widens the lighting structs that its included base built
// lighting_config from. The Windows Engine looks embedded structs up by
// name, so the latest definition is the one that counts.
func (d *Decl) relinkStructs() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, st := range d.Structs {
		for _, sec := range []*Section{st.Outgoing, st.Incoming} {
			if sec == nil {
				continue
			}
			for _, f := range sec.Fields {
				if cur := d.Structs[f.Type]; f.nested != nil && cur != nil {
					f.nested = cur
				}
			}
		}
	}
}

func (d *Decl) Api(name string) *Api {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Apis[name]
}

// ApiNames lists the declared APIs.
func (d *Decl) ApiNames() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, 0, len(d.Apis))
	for k := range d.Apis {
		out = append(out, k)
	}
	return out
}

// WantedValues returns the values last written to an api, whether or not
// the device took them (a wireless mouse asleep in its dongle's range does
// not), else its cached values.
func (d *Decl) WantedValues(api string) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.wanted[api]; ok {
		return copyMap(v)
	}
	return copyMap(d.cache[api])
}

func (d *Decl) setWanted(api string, v map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.wanted == nil {
		d.wanted = map[string]map[string]any{}
	}
	d.wanted[api] = copyMap(v)
}

// CachedValues returns the last values written to or read from an api.
func (d *Decl) CachedValues(api string) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return copyMap(d.cache[api])
}

func (d *Decl) setCache(api string, v map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cache == nil {
		d.cache = map[string]map[string]any{}
	}
	d.cache[api] = copyMap(v)
}

// BustCache forgets cached values so the next deploy writes everything.
func (d *Decl) BustCache() {
	d.mu.Lock()
	d.cache = nil
	d.mu.Unlock()
}

// FirmwareSupported is what (set-is-supported-version ...) recorded.
func (d *Decl) FirmwareSupported() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.firmwareSupported == nil || *d.firmwareSupported
}

func copyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// RunInit evaluates the device's (init ...) block, which reads firmware
// versions and brings the device into the state the Engine expects.
func (d *Decl) RunInit() error {
	if d.Init == nil {
		return nil
	}
	_, err := d.rt.evalBody(d.Init, d.Env)
	return err
}

// RunShutdown evaluates the device's (shutdown ...) block.
func (d *Decl) RunShutdown() error {
	if d.Shutdown == nil {
		return nil
	}
	_, err := d.rt.evalBody(d.Shutdown, d.Env)
	return err
}

// Connected reports whether the device's command interface is present.
func (d *Decl) Connected() bool { return d.rt.transport.Connected(d.target()) }

// SequenceForSetting maps a configuration key such as
// "aerox_5_wireless_z1_color_sequence" to the api that plays it.
func (d *Decl) SequenceForSetting(key string) (string, *Sequence) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for api, s := range d.sequences {
		if s.Name+"_sequence" == key || s.Template+"_sequence" == key {
			return api, s
		}
	}
	return "", nil
}

// TranslateSync hands a report from the sync interface to the spec's
// (translate_sync_data payload). It returns JSON settings the user
// changed on the device itself, or "".
func (d *Decl) TranslateSync(report []byte) (string, error) {
	v, err := d.Call("translate_sync_data", bytesObj(report))
	if err != nil || v == nil || !golisp.StringP(v) {
		return "", err
	}
	return golisp.StringValue(v), nil
}

// SyncSettings runs (sync_settings_function), which reads the device's
// current settings so GG's configuration can match the hardware.
func (d *Decl) SyncSettings() (string, error) {
	v, err := d.Call("sync_settings_function")
	if err != nil || v == nil || !golisp.StringP(v) {
		return "", err
	}
	return golisp.StringValue(v), nil
}

// OnboardConfigs reads the profiles stored in the device's onboard memory
// with the spec's (get_onboard_configs): one configuration settings map
// per slot, in slot order. It is empty for devices without onboard
// profiles and for firmware the spec does not read.
func (d *Decl) OnboardConfigs() ([]map[string]any, error) {
	if !d.SupportsOnboardProfiles || !d.HasFunction("get_onboard_configs") {
		return nil, nil
	}
	v, err := d.Call("get_onboard_configs")
	if err != nil || v == nil || !golisp.PairP(v) {
		return nil, err
	}
	var out []map[string]any
	for _, e := range golisp.ToArray(v) {
		m, _ := fromLisp(e).(map[string]any)
		if m == nil {
			return nil, fmt.Errorf("onboard profile %d is not a settings map", len(out))
		}
		out = append(out, m)
	}
	return out, nil
}

// SetOnboardConfig records which configuration onboard slot holds, for the
// spec's (get-onboard-profile-config): the profile key on the device then
// switches GG to it.
func (d *Decl) SetOnboardConfig(slot int, configID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.onboardConfigs == nil {
		d.onboardConfigs = map[int64]string{}
	}
	d.onboardConfigs[int64(slot)] = configID
}

func (d *Decl) onboardConfig(slot int64) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.onboardConfigs[slot]
}

// SetCachedValues records values as already present on the device.
func (d *Decl) SetCachedValues(api string, v map[string]any) { d.setCache(api, v) }

// PostDeploy runs (post_deploy save-to-flash) after a configuration
// deploy; older specs define it without the argument.
func (d *Decl) PostDeploy(saveToFlash bool) error {
	fn := d.Env.ValueOf(golisp.Intern("post_deploy"))
	if golisp.NilP(fn) || !golisp.FunctionOrPrimitiveP(fn) {
		return nil
	}
	if golisp.FunctionP(fn) && golisp.Length(golisp.FunctionValue(fn).Params) == 0 {
		_, err := d.Call("post_deploy")
		return err
	}
	_, err := d.Call("post_deploy", golisp.BooleanWithValue(saveToFlash))
	return err
}
