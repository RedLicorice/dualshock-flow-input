package engine

// Fixed pages of the left wheel. Each is eight things clockwise from up. Letters are not here: they come from the
// model, page by page. A leading '\x00' would mean "empty"; none is needed.
var (
	pageMarks   = [8]rune{'.', ',', '?', '!', '\'', ':', ';', '-'} // R1
	pageBrack   = [8]rune{'(', ')', '[', ']', '{', '}', '<', '>'}  // R1 + L1
	pageSymbols = [8]rune{'"', '/', '\\', '_', '@', '#', '&', '*'} // R1 + L2
	pageNum1    = [8]rune{'1', '2', '3', '4', '5', '6', '7', '8'}  // R2
	pageNum2    = [8]rune{'9', '0', '+', '-', '*', '/', '=', '%'}  // R2 + L1
	pageNum3    = [8]rune{'$', '€', '£', '^', '~', '|', '`', '°'}  // R2 + L2
)

// homeOrder is the letters by Italian frequency. A letter's home sector is its place in this list modulo eight, so
// the same letter sits in the same direction whenever it is on the wheel (and the thumb learns it) unless a
// neighbour with a better claim has taken the spot.
const homeOrder = "eaionlrtscdupmvghfbzqàèéìòùwxyjk"

func home(r rune) int {
	for i, c := range homeOrder {
		if c == r {
			return i % 8
		}
	}
	return 0
}

// place puts up to eight letters (best first) on the wheel: each tries its home sector, then the nearest free one.
func place(letters []rune) [8]rune {
	var out [8]rune
	order := [8]int{0, 1, -1, 2, -2, 3, -3, 4}
	for _, r := range letters {
		h := home(r)
		for _, d := range order {
			s := ((h+d)%8 + 8) % 8
			if out[s] == 0 {
				out[s] = r
				break
			}
		}
	}
	return out
}
