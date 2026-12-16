package ggcore

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ggl/internal/httpx"
)

// The client deploys a profile at /v1/loadouts/{id}/deploy; its Prism
// configuration goes to the loadoutChanged hook (Prism), not the Engine.
func TestDeployLoadoutRoute(t *testing.T) {
	c := testCore(t)
	c.srv = httpx.NewServer("gg", "")
	c.loadoutRoutes()
	var id string
	c.withLoadouts(func(st *loadoutState) (any, int) {
		st.Loadouts = append(st.Loadouts, Loadout{ID: "p1", Name: "Profile", Configs: []LoadoutConfig{{ConfigType: "prism", ConfigID: "cfg-1"}}})
		id = "p1"
		return nil, 200
	})
	var got []LoadoutConfig
	c.OnLoadoutChange(func(cfgs []LoadoutConfig) { got = cfgs })
	for _, path := range []string{"/v1/loadouts/" + id + "/deploy", "/v1/loadouts/missing/deploy"} {
		w := httptest.NewRecorder()
		c.srv.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		want := http.StatusOK
		if path != "/v1/loadouts/"+id+"/deploy" {
			want = http.StatusNotFound
		}
		if w.Code != want {
			t.Errorf("POST %s: %d, want %d", path, w.Code, want)
		}
	}
	if len(got) != 1 || got[0].ConfigType != "prism" || got[0].ConfigID != "cfg-1" {
		t.Errorf("hook got %+v", got)
	}
	if st := c.loadLoadouts(); st.ActiveID != id {
		t.Errorf("active profile %q", st.ActiveID)
	}
	w := httptest.NewRecorder()
	c.srv.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/loadouts/profiles/enable", nil))
	if st := c.loadLoadouts(); w.Code != http.StatusOK || !st.ProfilesEnabled {
		t.Errorf("profiles/enable: %d, enabled %v", w.Code, st.ProfilesEnabled)
	}
}

// The client reads a new custom profile's id from /loadouts/addCustom and
// deploys it; a deleted configuration leaves the profiles that held it.
func TestCustomProfileAndDeletedConfig(t *testing.T) {
	c := testCore(t)
	c.srv = httpx.NewServer("gg", "")
	c.loadoutRoutes()
	w := httptest.NewRecorder()
	c.srv.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/loadouts/addCustom", strings.NewReader(`{"name":"Work","binding":"1"}`)))
	var got struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.ID == "" {
		t.Fatalf("addCustom: %d %s", w.Code, w.Body)
	}
	if !c.deployLoadout(got.ID, true, "loadoutSwitchedManual") {
		t.Fatal("the new profile does not deploy")
	}

	c.withLoadouts(func(st *loadoutState) (any, int) {
		l := findLoadout(st, got.ID)
		l.Configs = []LoadoutConfig{
			{ConfigType: "engine", ConfigMetadata: "7", ConfigID: "gone"},
			{ConfigType: "engine", ConfigMetadata: "8", ConfigID: "kept"},
			{ConfigType: "prism", ConfigID: "gone"},
		}
		return nil, 200
	})
	c.ForgetConfig("engine", "gone")
	st := c.loadLoadouts()
	cfgs := findLoadout(&st, got.ID).Configs
	if len(cfgs) != 2 || cfgs[0].ConfigID != "kept" || cfgs[1].ConfigType != "prism" {
		t.Errorf("configs after the deletion: %+v", cfgs)
	}
}

// GG 126's side bar starts as the earlier pinnable tabs were (it shows
// only pinned entries with the apps tray on), and keeps an entry unpinned.
func TestSideNav(t *testing.T) {
	c := testCore(t)
	c.srv = httpx.NewServer("gg", "")
	c.ggezRoutes()
	get := func() []sideNavEntry {
		w := httptest.NewRecorder()
		c.srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sideNav", nil))
		var out []sideNavEntry
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	entries := get()
	if len(entries) != 6 {
		t.Fatalf("entries %+v", entries)
	}
	for _, e := range entries {
		want := e.Name == "Engine" || e.Name == "Sonar" || e.Name == "Moments"
		if e.IsPinned != want {
			t.Errorf("%s starts pinned %v", e.Name, e.IsPinned)
		}
	}
	sonar := "a866aabc-465d-4b2d-b726-38dfa1ba9c76"
	w := httptest.NewRecorder()
	c.srv.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/sideNav/"+sonar+"/false", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("unpin: %d", w.Code)
	}
	for _, e := range get() {
		if e.IsPinned != (e.Name == "Engine" || e.Name == "Moments") {
			t.Errorf("%s pinned %v after unpinning Sonar", e.Name, e.IsPinned)
		}
	}
}
