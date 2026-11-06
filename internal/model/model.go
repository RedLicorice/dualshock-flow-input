// Package model is Flow's Italian: which letter comes next, which words fit, and which word follows them. It is
// built offline from a text you own (flowtrain), kept small (a few MB, sorted arrays, no maps at run time) and
// adapted to you by a tiny user layer that counts what you actually type.
package model

import (
	"encoding/gob"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Model is the language data. The exported fields are what is saved.
type Model struct {
	Words  []string // sorted; Words[0] is "" = "start of a sentence"
	Counts []uint32 // how often each word occurs
	Bi     []uint64 // sorted pairs (previous word id <<32 | word id)
	BiN    []uint32 // how often each pair occurs
	Tri    []uint32 // letter trigram counts, nSyms^3, indexed [two letters back][one back][next]

	cum  []uint64 // prefix sums of Counts, for the weight of a whole range of words
	mu   sync.Mutex
	user user
}

type user struct {
	Uni map[string]uint32 `json:"uni"`
	Bi  map[string]uint32 `json:"bi"` // "previous word" + " " + "word"
}

const userWeight = 3 // one word you typed counts as this many in the book

// Empty is a model that knows nothing but Italian letter habits: the fallback when no book was trained.
func Empty() *Model {
	m := &Model{Words: []string{""}, Counts: []uint32{0}, Tri: make([]uint32, nSyms*nSyms*nSyms)}
	m.init()
	return m
}

func (m *Model) init() {
	m.cum = make([]uint64, len(m.Counts)+1)
	for i, c := range m.Counts {
		m.cum[i+1] = m.cum[i] + uint64(c)
	}
	if m.user.Uni == nil {
		m.user = user{Uni: map[string]uint32{}, Bi: map[string]uint32{}}
	}
	if len(m.Tri) != nSyms*nSyms*nSyms {
		m.Tri = make([]uint32, nSyms*nSyms*nSyms)
	}
}

// Save writes the model.
func (m *Model) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(f).Encode(m); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load reads a model written by Save.
func Load(path string) (*Model, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := &Model{}
	if err := gob.NewDecoder(f).Decode(m); err != nil {
		return nil, err
	}
	m.init()
	return m, nil
}

// LoadUser reads what Flow learned from you. A missing file is fine.
func (m *Model) LoadUser(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var u user
	if json.Unmarshal(raw, &u) == nil && u.Uni != nil && u.Bi != nil {
		m.mu.Lock()
		m.user = u
		m.mu.Unlock()
	}
}

// SaveUser writes the user layer.
func (m *Model) SaveUser(path string) error {
	m.mu.Lock()
	raw, _ := json.Marshal(m.user)
	m.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Learn counts a word you finished, after the word before it ("" at the start of a sentence).
func (m *Model) Learn(prev, word string) {
	if word == "" {
		return
	}
	m.mu.Lock()
	m.user.Uni[word]++
	m.user.Bi[prev+" "+word]++
	m.mu.Unlock()
}

// SeedUser counts the words of a text you wrote into the user layer, so your own vocabulary leads from the first
// day. Words and pairs seen fewer than min times are skipped: in a long history they are mostly typos and pastes.
// It adds to what is there, so seed once (or from a fresh user file).
func (m *Model) SeedUser(text string, min uint32) (words, pairs int) {
	uni := map[string]uint32{}
	bi := map[string]uint32{}
	prev := ""
	for _, t := range Tokens(text) {
		if t == "" {
			prev = ""
			continue
		}
		uni[t]++
		bi[prev+" "+t]++
		prev = t
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for w, n := range uni {
		if n >= min {
			m.user.Uni[w] += n
			words++
		}
	}
	for k, n := range bi {
		if n >= min {
			m.user.Bi[k] += n
			pairs++
		}
	}
	return words, pairs
}

// rng is the range of word ids that start with prefix.
func (m *Model) rng(prefix string) (lo, hi int) {
	lo = sort.SearchStrings(m.Words, prefix)
	hi = lo + sort.Search(len(m.Words)-lo, func(i int) bool { return !strings.HasPrefix(m.Words[lo+i], prefix) })
	return lo, hi
}

func (m *Model) id(w string) int {
	i := sort.SearchStrings(m.Words, w)
	if i < len(m.Words) && m.Words[i] == w {
		return i
	}
	return -1
}

// succ is the slice of Bi whose first word is a.
func (m *Model) succ(a int) (lo, hi int) {
	k := uint64(a) << 32
	lo = sort.Search(len(m.Bi), func(i int) bool { return m.Bi[i] >= k })
	hi = lo + sort.Search(len(m.Bi)-lo, func(i int) bool { return m.Bi[lo+i] >= k+1<<32 })
	return lo, hi
}
