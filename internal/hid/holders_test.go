package hid

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

// OpenRGB holding the keyboard's node is found; ggd itself and processes
// with other files open are not.
func TestHolders(t *testing.T) {
	root := t.TempDir()
	proc := func(pid, comm string, fds ...string) {
		dir := filepath.Join(root, pid, "fd")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(root, pid, "comm"), []byte(comm+"\n"), 0o644)
		for i, f := range fds {
			if err := os.Symlink(f, filepath.Join(dir, strconv.Itoa(i))); err != nil {
				t.Fatal(err)
			}
		}
	}
	proc(strconv.Itoa(os.Getpid()), "ggd", "/dev/hidraw3")
	proc("100", "openrgb", "/dev/null", "/dev/hidraw3")
	proc("200", "steam", "/dev/hidraw9")
	os.MkdirAll(filepath.Join(root, "self"), 0o755)
	old := procRoot
	procRoot = root
	defer func() { procRoot = old }()
	if got := Holders([]string{"/dev/hidraw3", "/dev/hidraw4"}); !reflect.DeepEqual(got, []string{"openrgb"}) {
		t.Errorf("holders %v, want openrgb", got)
	}
	if got := Holders([]string{"/dev/hidraw5"}); len(got) != 0 {
		t.Errorf("holders of an unused node %v", got)
	}
}
