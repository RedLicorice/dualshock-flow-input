package pad

import "testing"

// The codes are the ones the DualSense really reports (read from /proc/bus/input/devices: KEY 304.. and ABS 0-5, 16, 17).
func TestButtonsMapToTheDualSenseCodes(t *testing.T) {
	cases := []struct {
		code uint16
		b    Button
	}{{304, Cross}, {305, Circle}, {307, Triangle}, {308, Square}, {310, L1}, {311, R1}, {312, L2}, {313, R2}, {314, Share}, {315, Options}, {316, PS}, {317, L3}, {318, R3}}
	for _, c := range cases {
		var s State
		if !s.Apply(evKey, c.code, 1) || !s.Down(c.b) {
			t.Fatalf("code %d should press %v", c.code, c.b)
		}
		s.Apply(evKey, c.code, 0)
		if s.Down(c.b) {
			t.Fatalf("code %d should release %v", c.code, c.b)
		}
	}
	var s State
	if s.Apply(evKey, 999, 1) {
		t.Fatal("an unknown button changes nothing")
	}
}

func TestSticksAreCentredAndUpIsPositive(t *testing.T) {
	var s State
	s.Apply(evAbs, absX, 128)
	s.Apply(evAbs, absY, 128)
	if s.LX < -0.01 || s.LX > 0.01 || s.LY < -0.01 || s.LY > 0.01 {
		t.Fatalf("centre should be ~0, got %v,%v", s.LX, s.LY)
	}
	s.Apply(evAbs, absY, 0) // the pad reports up as 0
	s.Apply(evAbs, absRX, 255)
	if s.LY < 0.99 || s.RX < 0.99 {
		t.Fatalf("up should be +1 and right +1, got LY=%v RX=%v", s.LY, s.RX)
	}
}

func TestHatIsTheDpad(t *testing.T) {
	var s State
	s.Apply(evAbs, absHat0X, -1)
	s.Apply(evAbs, absHat0Y, -1)
	if !s.Down(Left) || !s.Down(Up) || s.Down(Right) || s.Down(Down) {
		t.Fatal("hat -1,-1 is left+up")
	}
	s.Apply(evAbs, absHat0X, 0)
	s.Apply(evAbs, absHat0Y, 1)
	if s.Down(Left) || s.Down(Up) || !s.Down(Down) {
		t.Fatal("hat 0,+1 is down")
	}
}

func TestTriggersAreAnalogToo(t *testing.T) {
	var s State
	s.Apply(evAbs, absZ, 255)
	if s.L2A != 1 {
		t.Fatalf("got %v", s.L2A)
	}
}
