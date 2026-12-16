package ggcore

import (
	"net/http"
	"strings"

	"ggl/internal/httpx"
)

// Endpoints that SteelSeriesGGEZ.exe (the .NET half of the Windows GG
// core) serves: the app key store, pinnable tabs, the apps tray, the
// taskbar menu and universal triggers.

type appKey struct {
	App   string `json:"app"`
	Key   string `json:"key"`
	Value any    `json:"value"`
}

// pinnableTab is one entry of the side navigation (pinned apps show in the
// sidebar, the rest live in the apps tray).
type pinnableTab struct {
	Name     string `json:"name"`
	IsPinned bool   `json:"isPinned"`
}

var defaultTabs = []pinnableTab{
	{"engine", true}, {"sonar", true}, {"moments", true},
	{"giveaways", false}, {"news", false}, {"aimtools", false},
}

func (c *Core) pinnableTabs() []pinnableTab {
	var tabs []pinnableTab
	if !c.db.Get("pinnableTabs", &tabs) || len(tabs) == 0 {
		tabs = append([]pinnableTab{}, defaultTabs...)
	}
	return tabs
}

// sideNavEntry is one of GG 126's side bar entries. With the apps tray on
// (useEnableAppsTray), the side bar shows only pinned entries, besides
// the page open; the others wait in the apps tray.
type sideNavEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsPinned bool   `json:"isPinned"`
}

// defaultSideNav are the side bar entries; each starts pinned as the
// earlier GG's pinnable tab of its name was (pinnableTabs): Engine, Sonar
// and Moments, and whatever else the user had pinned.
var defaultSideNav = []sideNavEntry{
	{ID: "08d12830-bc3c-427c-8f63-323091048d6a", Name: "Engine"},
	{ID: "a866aabc-465d-4b2d-b726-38dfa1ba9c76", Name: "Sonar"},
	{ID: "3a09d300-ae89-4367-8290-befdae0899e8", Name: "Moments"},
	{ID: "863eb1ca-ba76-4745-973c-c9d9f8aada19", Name: "Aimtools"},
	{ID: "0479d870-ba15-4179-8e82-de8e1efc0357", Name: "Giveaways"},
	{ID: "73bfab95-7eca-4d0b-9aa6-042925a8e54a", Name: "News"},
}

func (c *Core) sideNav() []sideNavEntry {
	var saved []sideNavEntry
	c.db.Get("sideNav", &saved)
	tabs := c.pinnableTabs()
	out := append([]sideNavEntry{}, defaultSideNav...)
	for i := range out {
		for _, t := range tabs {
			if strings.EqualFold(t.Name, out[i].Name) {
				out[i].IsPinned = t.IsPinned
			}
		}
		for _, e := range saved {
			if e.ID == out[i].ID {
				out[i].IsPinned = e.IsPinned
			}
		}
	}
	return out
}

func (c *Core) ggezRoutes() {
	s := c.srv
	s.Handle("GET /sideNav", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, c.sideNav())
	})
	s.Handle("POST /sideNav/{id}/{pinned}", func(w http.ResponseWriter, r *http.Request) {
		entries := c.sideNav()
		found := false
		for i := range entries {
			if entries[i].ID == r.PathValue("id") {
				entries[i].IsPinned, found = r.PathValue("pinned") == "true", true
			}
		}
		if !found {
			httpx.Error(w, http.StatusNotFound, "no such side bar entry")
			return
		}
		c.db.Set("sideNav", entries)
		c.Broadcast("EVENT_SIDE_NAV_ENTRY_CHANGED", map[string]any{})
		httpx.JSON(w, entries)
	})
	s.Handle("GET /v1/appKeyStore", func(w http.ResponseWriter, r *http.Request) {
		var keys []appKey
		c.db.Get("appKeys", &keys)
		app, key := r.URL.Query().Get("app"), r.URL.Query().Get("key")
		out := []appKey{}
		for _, k := range keys {
			if (app == "" || k.App == app) && (key == "" || k.Key == key) {
				out = append(out, k)
			}
		}
		if key != "" && len(out) == 1 {
			httpx.JSON(w, map[string]any{"appKey": out[0], "value": out[0].Value})
			return
		}
		httpx.JSON(w, map[string]any{"appKeys": out})
	})
	s.Handle("PUT /v1/appKeyStore", func(w http.ResponseWriter, r *http.Request) {
		p, _ := decode[appKey](r)
		var keys []appKey
		c.db.Get("appKeys", &keys)
		found := false
		for i := range keys {
			if keys[i].App == p.App && keys[i].Key == p.Key {
				keys[i].Value, found = p.Value, true
			}
		}
		if !found {
			keys = append(keys, p)
		}
		c.db.Set("appKeys", keys)
		c.Broadcast("EVENT_APP_KEYSTORE_CHANGED", p)
		httpx.OK(w)
	})

	s.Handle("GET /pinnableTab", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, c.pinnableTabs())
	})
	s.Handle("POST /pinnableTab", func(w http.ResponseWriter, r *http.Request) {
		p, _ := decode[pinnableTab](r)
		tabs := c.pinnableTabs()
		for i := range tabs {
			if tabs[i].Name == p.Name {
				tabs[i].IsPinned = p.IsPinned
			}
		}
		c.db.Set("pinnableTabs", tabs)
		c.Broadcast("EVENT_PINNABLE_TAB_CHANGED", p)
		httpx.JSON(w, tabs)
	})

	s.Handle("GET /appsTray", func(w http.ResponseWriter, r *http.Request) {
		enabled := true
		c.db.Get("appsTrayEnabled", &enabled)
		httpx.JSON(w, map[string]any{"enabled": enabled})
	})
	s.Handle("POST /appsTray", func(w http.ResponseWriter, r *http.Request) {
		p, _ := decode[struct {
			Enabled bool `json:"enabled"`
		}](r)
		c.db.Set("appsTrayEnabled", p.Enabled)
		c.Broadcast("EVENT_APPS_TRAY_ENABLE_CHANGED", map[string]any{"enabled": p.Enabled})
		httpx.OK(w)
	})

	s.Handle("GET /universalTriggers", func(w http.ResponseWriter, r *http.Request) {
		var t []any
		c.db.Get("universalTriggers", &t)
		if t == nil {
			t = []any{}
		}
		httpx.JSON(w, map[string]any{"universalTriggers": t})
	})
	s.Handle("POST /universalTriggers", func(w http.ResponseWriter, r *http.Request) {
		p, _ := decode[struct {
			UniversalTriggers []any `json:"universalTriggers"`
		}](r)
		c.db.Set("universalTriggers", p.UniversalTriggers)
		httpx.OK(w)
	})
	s.Handle("POST /windowInformation", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, map[string]any{"windows": []any{}})
	})
}
