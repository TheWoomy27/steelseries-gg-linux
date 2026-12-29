package ggcore

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ggl/internal/httpx"
)

// GG's "Add manually" button sends PUT /v1/addGame {"path": <file>} and
// shows the name of the game in the reply's "addGame".
func TestAddGameRoute(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no Steam, Heroic or Lutris games
	c := testCore(t)
	c.srv = httpx.NewServer("gg", "")
	c.gameRoutes()
	const exe = "/home/u/Faugus/battlenet/drive_c/Program Files (x86)/World of Warcraft/_retail_/Wow.exe"
	add := func(body string) (int, ScannedGame) {
		w := httptest.NewRecorder()
		c.srv.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/v1/addGame", strings.NewReader(body)))
		var reply struct {
			AddGame ScannedGame `json:"addGame"`
		}
		json.Unmarshal(w.Body.Bytes(), &reply)
		return w.Code, reply.AddGame
	}
	body, _ := json.Marshal(map[string]string{"path": exe})
	code, g := add(string(body))
	if code != http.StatusOK || g.ID == "" || g.Name != "Wow" || g.ExePath != exe || g.ScannerID != scannerManual {
		t.Fatalf("add: %d %+v", code, g)
	}
	if code, again := add(string(body)); code != http.StatusOK || again.ID != g.ID {
		t.Errorf("same file again: %d %+v, want the game %s", code, again, g.ID)
	}
	if code, _ := add(`{}`); code != http.StatusBadRequest {
		t.Errorf("no path: %d, want 400", code)
	}
	games := c.scanGames()
	if len(games) != 1 || games[0].ID != g.ID {
		t.Errorf("library %+v, want only %s", games, g.ID)
	}
}
