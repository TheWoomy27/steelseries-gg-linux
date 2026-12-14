package hid

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// procRoot is /proc, a variable for tests.
var procRoot = "/proc"

// Holders names the other processes that have any of the hidraw nodes in
// paths open, such as OpenRGB, which keeps open each device it controls.
// Processes this one can't look into (other users') are left out.
func Holders(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	want := make(map[string]bool, len(paths))
	for _, p := range paths {
		want[p] = true
	}
	self := strconv.Itoa(os.Getpid())
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		pid := e.Name()
		if pid == self || pid[0] < '0' || pid[0] > '9' {
			continue
		}
		dir := filepath.Join(procRoot, pid, "fd")
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			if target, err := os.Readlink(filepath.Join(dir, fd.Name())); err == nil && want[target] {
				comm, _ := os.ReadFile(filepath.Join(procRoot, pid, "comm"))
				name := strings.TrimSpace(string(comm))
				if name == "" {
					name = "pid " + pid
				}
				out = append(out, name)
				break
			}
		}
	}
	return out
}
