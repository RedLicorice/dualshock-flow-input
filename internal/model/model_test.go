package model

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestTokens(t *testing.T) {
	got := Tokens("L'amore, dell’uomo. Perché è così? Caffè!")
	want := []string{"l'", "amore", "dell'", "uomo", "", "perché", "è", "così", "", "caffè", ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

const corpus = `Il gatto mangia il topo. Il gatto beve il latte. Il cane mangia la carne. La carne è buona.
Il gatto dorme. Il gatto dorme sul divano. Il gatto mangia ancora. Il cane dorme.`

func trained() *Model {
	b := NewBuilder()
	b.Add(corpus)
	return b.Build(1)
}

func TestLettersFollowTheWordsOfTheBook(t *testing.T) {
	m := trained()
	got := m.Letters("", "ga")
	if got[0].R != 't' {
		t.Fatalf("after 'ga' the book only has gatto, want t first, got %q", got[0].R)
	}
	// a letter the book never showed after the prefix still gets a (small) place
	if len(got) != nLetters || got[len(got)-1].P <= 0 {
		t.Fatal("every letter must stay reachable")
	}
}

func TestLettersAtWordStartUseThePreviousWord(t *testing.T) {
	m := trained()
	got := m.Letters("il", "")
	if got[0].R != 'g' { // "il gatto" x5 beats "il cane" x3
		t.Fatalf("after 'il' want g first, got %q", got[0].R)
	}
}

func TestUnknownWordFallsBackToTrigrams(t *testing.T) {
	m := trained()
	got := m.Letters("", "gatt") // known: o
	if got[0].R != 'o' {
		t.Fatalf("want o, got %q", got[0].R)
	}
	got = m.Letters("", "zzq") // nothing like it: still returns a full ranking, no NaN
	for _, s := range got {
		if s.P != s.P || s.P < 0 {
			t.Fatalf("bad probability %v", s)
		}
	}
}

func TestSuggestWordsAndNext(t *testing.T) {
	m := trained()
	c := m.Suggest("il", "", 3)
	if len(c) == 0 || c[0].Word != "gatto" {
		t.Fatalf("after 'il' want gatto first, got %+v", c)
	}
	if c[0].Next != "mangia" && c[0].Next != "dorme" {
		t.Fatalf("after gatto want mangia/dorme, got %q", c[0].Next)
	}
	c = m.Suggest("", "ca", 5)
	for _, x := range c {
		if len(x.Word) < 2 || x.Word[:2] != "ca" {
			t.Fatalf("%q does not start with ca", x.Word)
		}
	}
	if c = m.Suggest("", "gatto", 5); len(c) != 0 {
		t.Fatalf("the typed word itself is not a suggestion, got %+v", c)
	}
}

func TestLearnPutsYourWordsFirst(t *testing.T) {
	m := trained()
	for i := 0; i < 5; i++ {
		m.Learn("il", "giardino")
	}
	c := m.Suggest("il", "g", 3)
	if c[0].Word != "giardino" {
		t.Fatalf("a word you type often should lead, got %+v", c)
	}
}

func TestSeedUserKeepsRepeatedWordsOnly(t *testing.T) {
	m := trained()
	words, pairs := m.SeedUser("il giardino. il giardino. un refactor", 2)
	if words != 2 || pairs != 2 { // "il", "giardino" and the pairs " il", "il giardino"
		t.Fatalf("want 2 words and 2 pairs, got %d and %d", words, pairs)
	}
	if c := m.Suggest("il", "g", 3); c[0].Word != "giardino" {
		t.Fatalf("a seeded word should lead, got %+v", c)
	}
	if c := m.Suggest("", "refa", 3); len(c) != 0 {
		t.Fatalf("a word seen once is not seeded, got %+v", c)
	}
}

func TestSaveLoad(t *testing.T) {
	m := trained()
	p := filepath.Join(t.TempDir(), "m.gob")
	if err := m.Save(p); err != nil {
		t.Fatal(err)
	}
	l, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(l.Suggest("il", "", 3), m.Suggest("il", "", 3)) {
		t.Fatal("a loaded model must answer like the saved one")
	}
	m.Learn("", "ciao")
	u := filepath.Join(t.TempDir(), "u.json")
	if err := m.SaveUser(u); err != nil {
		t.Fatal(err)
	}
	l.LoadUser(u)
	if c := l.Suggest("", "cia", 1); len(c) != 1 || c[0].Word != "ciao" {
		t.Fatalf("user layer lost: %+v", c)
	}
}

func TestEmptyModelStillRanksLetters(t *testing.T) {
	got := Empty().Letters("", "")
	if got[0].R != 'e' && got[0].R != 'a' && got[0].R != 'i' {
		t.Fatalf("Italian prior should lead with a vowel, got %q", got[0].R)
	}
	if len(Empty().Suggest("", "a", 3)) != 0 {
		t.Fatal("no words, no suggestions")
	}
}
