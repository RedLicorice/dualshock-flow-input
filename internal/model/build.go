package model

import "sort"

// Builder counts words, pairs and letter trigrams from text. Used by flowtrain, never by the daemon.
type Builder struct {
	uni map[string]uint32
	bi  map[[2]string]uint32
	tri []uint32
}

// NewBuilder starts empty.
func NewBuilder() *Builder {
	return &Builder{uni: map[string]uint32{}, bi: map[[2]string]uint32{}, tri: make([]uint32, nSyms*nSyms*nSyms)}
}

// Add counts one text.
func (b *Builder) Add(text string) {
	prev := ""
	for _, t := range Tokens(text) {
		if t == "" {
			prev = ""
			continue
		}
		b.uni[t]++
		b.bi[[2]string{prev, t}]++
		prev = t
		c2, c1 := boundary, boundary
		for _, r := range t {
			i := Idx(r)
			b.tri[(c2*nSyms+c1)*nSyms+i]++
			c2, c1 = c1, i
		}
	}
}

// Build freezes the counts. Words seen fewer than minWord times are dropped: in a scanned book they are mostly
// recognition errors.
func (b *Builder) Build(minWord uint32) *Model {
	words := []string{""}
	for w, c := range b.uni {
		if c >= minWord {
			words = append(words, w)
		}
	}
	sort.Strings(words)
	id := make(map[string]uint32, len(words))
	counts := make([]uint32, len(words))
	for i, w := range words {
		id[w] = uint32(i)
		counts[i] = b.uni[w]
	}
	type pair struct {
		k uint64
		n uint32
	}
	var ps []pair
	for k, n := range b.bi {
		a, aok := id[k[0]]
		c, cok := id[k[1]]
		if aok && cok {
			ps = append(ps, pair{uint64(a)<<32 | uint64(c), n})
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].k < ps[j].k })
	m := &Model{Words: words, Counts: counts, Tri: b.tri, Bi: make([]uint64, len(ps)), BiN: make([]uint32, len(ps))}
	for i, p := range ps {
		m.Bi[i], m.BiN[i] = p.k, p.n
	}
	m.init()
	return m
}
