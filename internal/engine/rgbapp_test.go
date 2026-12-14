package engine

import "testing"

// GG steps aside for OpenRGB and SignalRGB, not for other programs that
// hold devices: Wine's device host holds every device for any Wine
// program or Proton game.
func TestRGBApp(t *testing.T) {
	for _, c := range []struct {
		holders []string
		want    string
	}{
		{[]string{"winedevice.exe", "openrgb"}, "OpenRGB"},
		{[]string{"SignalRgb"}, "SignalRGB"},
		{[]string{"winedevice.exe"}, ""},
		{[]string{"steam"}, ""},
		{nil, ""},
	} {
		if got := rgbApp(c.holders); got != c.want {
			t.Errorf("rgbApp(%v) = %q, want %q", c.holders, got, c.want)
		}
	}
}
