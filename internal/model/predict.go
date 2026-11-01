package model

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Scored is a letter and how likely it is next.
type Scored struct {
	R rune
	P float64
}

// Cand is a word suggestion, with the word that most often follows it.
type Cand struct {
	Word string
	P    float64
	Next string
}

// Rough Italian letter shares (percent). A whisper of this keeps every letter reachable even in a context the book
// never showed, and it is the only knowledge the Empty model has.
var prior = map[rune]float64{
	'e': 11.8, 'a': 11.7, 'i': 11.3, 'o': 9.8, 'n': 6.9, 'l': 6.5, 'r': 6.4, 't': 5.6, 's': 4.9, 'c': 4.5, 'd': 3.7,
	'p': 3.1, 'u': 3.0, 'm': 2.5, 'v': 2.1, 'g': 1.6, 'h': 1.5, 'f': 1.2, 'b': 0.9, 'z': 0.5, 'q': 0.5, 'à': 0.5,
	'è': 0.5, 'ì': 0.2, 'ò': 0.2, 'ù': 0.2, 'é': 0.1, 'w': 0.05, 'x': 0.05, 'y': 0.05, 'j': 0.05, 'k': 0.05,
}

// lexical returns, for each possible next character, the weight of the words that continue prefix that way.
func (m *Model) lexical(prefix string) (per [nSyms]float64) {
	runes := []rune(Letters + "'")
	for i, c := range runes {
		lo, hi := m.rng(prefix + string(c))
		per[i] = float64(m.cum[hi] - m.cum[lo])
	}
	m.mu.Lock()
	for w, n := range m.user.Uni {
		if strings.HasPrefix(w, prefix) && len(w) > len(prefix) {
			r, _ := utf8.DecodeRuneInString(w[len(prefix):])
			if i := Idx(r); i >= 0 {
				per[i] += userWeight * float64(n)
			}
		}
	}
	m.mu.Unlock()
	return per
}

// pairs lists the words seen after prev as (id, count). Words only in the user layer come back by string.
func (m *Model) pairs(prev string) (ids map[int]float64, user map[string]float64) {
	ids = map[int]float64{}
	user = map[string]float64{}
	if a := m.id(prev); a >= 0 {
		lo, hi := m.succ(a)
		for i := lo; i < hi; i++ {
			ids[int(m.Bi[i]&0xffffffff)] += float64(m.BiN[i])
		}
	}
	m.mu.Lock()
	pre := prev + " "
	for k, n := range m.user.Bi {
		if strings.HasPrefix(k, pre) {
			user[k[len(pre):]] += userWeight * float64(n)
		}
	}
	m.mu.Unlock()
	return ids, user
}

// Letters ranks the 32 letters by how likely each is after prefix (the word typed so far, lowercase), given the word
// before it. It mixes three views: the words the book has (strong when the prefix is known), the words that follow
// the previous word (sharp at the start of a word), and letter trigrams (the safety net for words it never saw).
func (m *Model) Letters(prev, prefix string) []Scored {
	lex := m.lexical(prefix)
	var lexSum float64
	for i := 0; i < nLetters; i++ {
		lexSum += lex[i]
	}

	// words after prev, restricted to the prefix, by next character
	var bi [nSyms]float64
	var biSum float64
	ids, usr := m.pairs(prev)
	lo, hi := m.rng(prefix)
	for id, n := range ids {
		if id >= lo && id < hi && len(m.Words[id]) > len(prefix) {
			r, _ := utf8.DecodeRuneInString(m.Words[id][len(prefix):])
			if i := Idx(r); i >= 0 && i < nLetters {
				bi[i] += n
				biSum += n
			}
		}
	}
	for w, n := range usr {
		if strings.HasPrefix(w, prefix) && len(w) > len(prefix) {
			r, _ := utf8.DecodeRuneInString(w[len(prefix):])
			if i := Idx(r); i >= 0 && i < nLetters {
				bi[i] += n
				biSum += n
			}
		}
	}

	// trigram over the last two characters, with a word start counted as two boundaries
	c2, c1 := boundary, boundary
	for _, r := range prefix {
		c2, c1 = c1, Idx(r)
	}
	var tri [nSyms]float64
	var triSum float64
	base := (c2*nSyms + c1) * nSyms
	for i := 0; i < nLetters; i++ {
		tri[i] = float64(m.Tri[base+i]) + 0.05
		triSum += tri[i]
	}

	beta := biSum / (biSum + 3)
	gamma := 3 / (lexSum + 3)
	var priorSum float64
	for _, p := range prior {
		priorSum += p
	}
	out := make([]Scored, nLetters)
	for i, r := range []rune(Letters) {
		var plex, pbi float64
		if lexSum > 0 {
			plex = lex[i] / lexSum
		}
		if biSum > 0 {
			pbi = bi[i] / biSum
		}
		p := (1-gamma)*((1-beta)*plex+beta*pbi) + gamma*(tri[i]/triSum)
		p = 0.97*p + 0.03*prior[r]/priorSum
		out[i] = Scored{r, p}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].P > out[b].P })
	return out
}

// Suggest returns the n best words that continue prefix, given the word before it. An empty prefix gives next-word
// suggestions: the words that follow prev, then the commonest words.
func (m *Model) Suggest(prev, prefix string, n int) []Cand {
	lo, hi := m.rng(prefix)
	ids, usr := m.pairs(prev)

	var totU, totB float64
	m.mu.Lock()
	uni := m.user.Uni
	for id := lo; id < hi; id++ {
		if id == 0 {
			continue
		}
		totU += float64(m.Counts[id]) + userWeight*float64(uni[m.Words[id]])
		totB += ids[id]
	}
	for w, c := range uni {
		if strings.HasPrefix(w, prefix) && m.id(w) < 0 {
			totU += userWeight * float64(c)
		}
	}
	m.mu.Unlock()
	for w, c := range usr {
		if strings.HasPrefix(w, prefix) && m.id(w) < 0 {
			totB += c
		}
	}
	beta := totB / (totB + 2)

	type scored struct {
		w string
		p float64
	}
	var all []scored
	score := func(w string, uniN, biN float64) {
		if w == "" || w == prefix {
			return
		}
		var pu, pb float64
		if totU > 0 {
			pu = uniN / totU
		}
		if totB > 0 {
			pb = biN / totB
		}
		if p := (1-beta)*pu + beta*pb; p > 0 {
			all = append(all, scored{w, p})
		}
	}
	m.mu.Lock()
	for id := lo; id < hi; id++ {
		w := m.Words[id]
		score(w, float64(m.Counts[id])+userWeight*float64(uni[w]), ids[id]+usr[w])
	}
	for w, c := range uni {
		if strings.HasPrefix(w, prefix) && m.id(w) < 0 {
			score(w, userWeight*float64(c), usr[w])
		}
	}
	m.mu.Unlock()
	sort.Slice(all, func(a, b int) bool {
		if all[a].p != all[b].p {
			return all[a].p > all[b].p
		}
		return all[a].w < all[b].w
	})
	if len(all) > n {
		all = all[:n]
	}
	out := make([]Cand, len(all))
	for i, s := range all {
		out[i] = Cand{Word: s.w, P: s.p, Next: m.nextOf(s.w)}
	}
	return out
}

// nextOf is the word that most often follows w in the book.
func (m *Model) nextOf(w string) string {
	a := m.id(w)
	if a < 0 {
		return ""
	}
	lo, hi := m.succ(a)
	best, bestN := -1, uint32(0)
	for i := lo; i < hi; i++ {
		if m.BiN[i] > bestN {
			best, bestN = int(m.Bi[i]&0xffffffff), m.BiN[i]
		}
	}
	if best <= 0 {
		return ""
	}
	return m.Words[best]
}
