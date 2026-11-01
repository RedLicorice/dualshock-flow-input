package engine

import "math"

// picker turns one stick into "choose one of eight directions". Push past press to start, roll around the rim to
// change your mind, let go (below release) and the direction you were holding is chosen. The way back through the
// middle does not count, and neither does the spring-back past centre.
type picker struct {
	on  bool
	sel int
}

// sectorOf: 0 is up, 1 up-right, 2 right, ... clockwise. Stick Y is +up.
func sectorOf(x, y float64) (idx int, deg float64) {
	deg = math.Atan2(x, y) * 180 / math.Pi
	if deg < 0 {
		deg += 360
	}
	return int(math.Round(deg/45)) % 8, deg
}

// angDiff is the shortest distance between two bearings.
func angDiff(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 360)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// feed takes the stick position and returns the chosen sector when the gesture ends, else -1.
func (p *picker) feed(x, y, press, release float64) int {
	mag := math.Hypot(x, y)
	if !p.on {
		if mag >= press {
			p.on = true
			p.sel, _ = sectorOf(x, y)
		}
		return -1
	}
	if mag < release {
		p.on = false
		return p.sel
	}
	if mag >= (press+release)/2 {
		idx, deg := sectorOf(x, y)
		// hysteresis: a bearing has to be clearly inside the next sector before the choice moves
		if idx != p.sel && angDiff(deg, float64(p.sel)*45) > 28 {
			p.sel = idx
		}
	}
	return -1
}

// cancel drops a gesture without choosing.
func (p *picker) cancel() { p.on = false }
