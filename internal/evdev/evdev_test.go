package evdev

import "testing"

const sample = `I: Bus=0005 Vendor=054c Product=0ce6 Version=8100
N: Name="DualSense Wireless Controller Motion Sensors"
H: Handlers=event20 js2

I: Bus=0005 Vendor=054c Product=0ce6 Version=8100
N: Name="DualSense Wireless Controller"
H: Handlers=event19 js1

I: Bus=0005 Vendor=054c Product=0ce6 Version=8100
N: Name="DualSense Wireless Controller Touchpad"
H: Handlers=mouse4 event21
`

func TestFindExactName(t *testing.T) {
	got, err := findIn(sample, "DualSense Wireless Controller")
	if err != nil || got != "/dev/input/event19" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := findIn(sample, "Nope"); err == nil {
		t.Fatal("expected an error for a missing device")
	}
}
