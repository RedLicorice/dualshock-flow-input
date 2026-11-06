// flowtrain builds Flow's language model from texts you own: .epub or .txt files given as arguments (or in
// FLOW_CORPUS, separated by ":"). The model goes to FLOW_MODEL. The texts are read, counted and forgotten:
// only word counts are kept.
package main

import (
	"archive/zip"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"flow/internal/config"
	"flow/internal/model"
)

var (
	tag   = regexp.MustCompile(`(?s)<(script|style)[^>]*>.*?</(script|style)>|<[^>]+>`)
	block = regexp.MustCompile(`(?i)</(p|div|h[1-6]|li|br)\s*>|<br\s*/?>`)
	digit = regexp.MustCompile(`\d+`)
)

func pageText(markup string) string {
	markup = block.ReplaceAllString(markup, ".\n") // a paragraph ends a sentence
	return html.UnescapeString(tag.ReplaceAllString(markup, " "))
}

// epubText returns the text of every page in reading order (page_2 before page_10).
func epubText(path string) (string, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer z.Close()
	var pages []*zip.File
	for _, f := range z.File {
		if l := strings.ToLower(f.Name); strings.HasSuffix(l, ".xhtml") || strings.HasSuffix(l, ".html") || strings.HasSuffix(l, ".htm") {
			pages = append(pages, f)
		}
	}
	key := func(s string) (string, int) {
		d := digit.FindString(filepath.Base(s))
		n, _ := strconv.Atoi(d)
		return filepath.Dir(s), n
	}
	sort.Slice(pages, func(i, j int) bool {
		di, ni := key(pages[i].Name)
		dj, nj := key(pages[j].Name)
		if di != dj {
			return di < dj
		}
		return ni < nj
	})
	var sb strings.Builder
	for _, f := range pages {
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(rc)
		rc.Close()
		sb.WriteString(pageText(string(raw)))
		sb.WriteByte('\n')
	}
	return sb.String(), nil
}

// eval trains on the first 90% of the text and measures on the last 10%, which the model has not seen. It reports how
// often the right letter is on the wheel and how many gestures a word costs against typing it letter by letter.
func eval(text string) {
	cut := len(text) * 9 / 10
	for cut < len(text) && text[cut] != '\n' && text[cut] != ' ' {
		cut++
	}
	b := model.NewBuilder()
	b.Add(text[:cut])
	m := b.Build(2)
	toks := model.Tokens(text[cut:])
	var letters, top8, top16 int
	var gestures, plain, words, found int
	prev := ""
	for n, w := range toks {
		if w == "" {
			prev = ""
			continue
		}
		rs := []rune(w)
		if n%4 == 0 {
			words++
			need, hit := len(rs), false
			for k := 0; k < len(rs); k++ {
				for _, c := range m.Suggest(prev, string(rs[:k]), 8) {
					if c.Word == w {
						need, hit = k, true
					}
				}
				if hit {
					break
				}
			}
			cost := 1 // the gesture that takes the word (or the space)
			for k := 0; k < need; k++ {
				ranked := m.Letters(prev, string(rs[:k]))
				pos := len(ranked)
				for i, s := range ranked {
					if s.R == rs[k] {
						pos = i
					}
				}
				cost += 1 + pos/8 // a letter off the first page costs a modifier on top
				letters++
				if pos < 8 {
					top8++
				}
				if pos < 16 {
					top16++
				}
			}
			if hit {
				found++
			}
			gestures += cost
			plain += len(rs) + 1
		}
		prev = w
	}
	fmt.Printf("held-out words measured: %d\n", words)
	fmt.Printf("right word on the wheel before the end: %.0f%%\n", 100*float64(found)/float64(words))
	fmt.Printf("letters typed on the way: %.0f%% on the first page of the wheel, %.0f%% within two pages\n", 100*float64(top8)/float64(letters), 100*float64(top16)/float64(letters))
	fmt.Printf("gestures per character: %.2f   (typing every letter and a space would be 1.00)\n", float64(gestures)/float64(plain))
}

// seedUser adds the words of texts you wrote (see deploy/sessions-text.py) to the user layer, FLOW_USER. Stop the
// daemon first: it writes its own copy of that file when it quits.
func seedUser(env config.Env, files []string) {
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "usage: flowtrain -user vocab.txt [more.txt ...]")
		os.Exit(2)
	}
	m := model.Empty()
	m.LoadUser(env.User)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		w, p := m.SeedUser(string(raw), 2)
		fmt.Printf("read %s: %d words and %d word pairs seen at least twice\n", filepath.Base(f), w, p)
	}
	if err := m.SaveUser(env.User); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	st, _ := os.Stat(env.User)
	fmt.Printf("user layer -> %s (%.1f MB)\n", env.User, float64(st.Size())/1e6)
}

func main() {
	env := config.FromEnv()
	files := os.Args[1:]
	if len(files) > 0 && files[0] == "-user" {
		seedUser(env, files[1:])
		return
	}
	doEval := false
	if len(files) > 0 && files[0] == "-eval" {
		doEval, files = true, files[1:]
	}
	if len(files) == 0 && os.Getenv("FLOW_CORPUS") != "" {
		files = strings.Split(os.Getenv("FLOW_CORPUS"), ":")
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "usage: flowtrain book.epub [more.txt ...]   (or set FLOW_CORPUS)")
		os.Exit(2)
	}
	b := model.NewBuilder()
	var all strings.Builder
	for _, f := range files {
		var text string
		if strings.HasSuffix(strings.ToLower(f), ".epub") {
			t, err := epubText(f)
			if err != nil {
				fmt.Fprintln(os.Stderr, f+":", err)
				os.Exit(1)
			}
			text = t
		} else {
			raw, err := os.ReadFile(f)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			text = string(raw)
		}
		b.Add(text)
		all.WriteString(text)
		fmt.Printf("read %s: %d characters\n", filepath.Base(f), len(text))
	}
	if doEval {
		eval(all.String())
		return
	}
	m := b.Build(2)
	if err := m.Save(env.Model); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	st, _ := os.Stat(env.Model)
	fmt.Printf("model: %d words, %d pairs -> %s (%.1f MB)\n", len(m.Words), len(m.Bi), env.Model, float64(st.Size())/1e6)
}
