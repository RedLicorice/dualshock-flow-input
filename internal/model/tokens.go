package model

import "unicode"

// Letters is every letter the wheel can offer, in the order of the model's tables: a-z and the Italian accents.
const Letters = "abcdefghijklmnopqrstuvwxyzàèéìòù"

const (
	nLetters = 32 // len([]rune(Letters))
	apos     = 32 // the apostrophe: it ends an elided word (l', dell')
	boundary = 33 // "before the first letter of a word", in the letter model
	nSyms    = 34 // table width
)

var letterIdx = func() map[rune]int {
	m := map[rune]int{}
	for i, r := range []rune(Letters) {
		m[r] = i
	}
	m['\''] = apos
	return m
}()

// Idx is the table index of a letter or apostrophe, or -1.
func Idx(r rune) int {
	if i, ok := letterIdx[r]; ok {
		return i
	}
	return -1
}

// compose joins a base vowel and a combining accent (grave U+0300, acute U+0301) when the result is an Italian letter.
func compose(base, mark rune) rune {
	if mark == 0x300 {
		switch base {
		case 'a':
			return 'à'
		case 'e':
			return 'è'
		case 'i':
			return 'ì'
		case 'o':
			return 'ò'
		case 'u':
			return 'ù'
		}
	}
	if mark == 0x301 && base == 'e' {
		return 'é'
	}
	return base
}

func foldRune(r rune) rune {
	switch r {
	case '’', '‘', '‛', '′', '`', '´':
		return '\''
	}
	return unicode.ToLower(r)
}

// Tokens splits text into lowercase words. An apostrophe between letters ends the word and stays on it ("dell'",
// then "amore"). A sentence break is the empty string. Anything else that is not a letter just separates words.
func Tokens(text string) []string {
	var out []string
	var cur []rune
	brk := func() {
		if n := len(out); n > 0 && out[n-1] != "" {
			out = append(out, "")
		}
	}
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = cur[:0]
		}
	}
	rs := []rune(text)
	for i, r0 := range rs {
		r := foldRune(r0)
		switch {
		case r == '\'':
			if len(cur) > 0 && i+1 < len(rs) && Idx(foldRune(rs[i+1])) >= 0 && foldRune(rs[i+1]) != '\'' {
				cur = append(cur, '\'')
			}
			flush()
		case r == 0x300 || r == 0x301:
			if len(cur) > 0 {
				cur[len(cur)-1] = compose(cur[len(cur)-1], r)
			}
		case Idx(r) >= 0:
			cur = append(cur, r)
		case r == '.' || r == '?' || r == '!' || r == ';' || r == ':' || r == '\n':
			flush()
			brk()
		default:
			flush()
		}
	}
	flush()
	return out
}
