// Command hanzic builds hanzi.txt, the Han character table of
// the KC1 codec, from a word frequency list and the OpenCC converter.
//
// Every word is converted to Traditional (Taiwan) form in context, so that for
// instance 发 is counted as 發 or 髮, and characters are ranked by frequency.
// Each entry is the Traditional character, followed by its Simplified form when
// the two differ. The codec only ever sees this file, so an OpenCC upgrade
// cannot silently change the wire format.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/longbridgeapp/opencc"
)

func main() {
	out := flag.String("out", "../hanzi.txt", "output table")
	freq := flag.String("freq", "dict.txt", "word frequency list, one \"word count\" per line; "+
		"the committed table uses https://raw.githubusercontent.com/fxsjy/jieba/v0.42.1/jieba/dict.txt (MIT)")
	flag.Parse()

	s2t, err := opencc.New("s2tw")
	if err != nil {
		log.Fatal(err)
	}
	t2s, err := opencc.New("t2s")
	if err != nil {
		log.Fatal(err)
	}

	simplify := func(r rune) rune {
		s, err := t2s.Convert(string(r))
		if err != nil {
			log.Fatal(err)
		}
		if out := []rune(s); len(out) == 1 {
			return out[0]
		}
		return r
	}

	f, err := os.Open(*freq)
	if err != nil {
		log.Fatalf("open word frequency list: %v (see -h)", err)
	}
	defer f.Close()

	count := make(map[rune]int, 8192)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		n, err := strconv.Atoi(fields[1])
		if err != nil {
			log.Fatalf("bad frequency in %q: %v", sc.Text(), err)
		}
		traditional, err := s2t.Convert(fields[0])
		if err != nil {
			log.Fatal(err)
		}
		from, to := []rune(fields[0]), []rune(traditional)
		for i, r := range to {
			if !unicode.Is(unicode.Han, r) {
				continue
			}
			count[r] += n
			// 着 becomes 著, which does not fold back to 着: keep such a
			// Simplified character in the table under its own name.
			if len(from) == len(to) && from[i] != r && simplify(r) != from[i] {
				count[from[i]] += n
			}
		}
	}
	if err := sc.Err(); err != nil {
		log.Fatal(err)
	}

	// Every pair OpenCC knows is in the table, however rare.
	simplified := make(map[rune]bool, 4096)
	for _, block := range [][2]rune{{0x3400, 0x9FFF}, {0x20000, 0x3FFFF}} {
		for r := block[0]; r <= block[1]; r++ {
			if s := simplify(r); s != r {
				count[r] += 0
				simplified[s] = true
			}
		}
	}

	// Japanese forms that are in neither Chinese script (駅 for 驛) are not in the
	// word list. They rank below the character they stand for, as most text that
	// uses this table is Chinese. Those that are also Simplified (国) are reached
	// by folding.
	if err := addJapanese(count, simplified); err != nil {
		log.Fatal(err)
	}

	ranked := make([]rune, 0, len(count))
	for r := range count {
		ranked = append(ranked, r)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if count[ranked[i]] != count[ranked[j]] {
			return count[ranked[i]] > count[ranked[j]]
		}
		return ranked[i] < ranked[j]
	})

	var b strings.Builder
	folded := 0
	for i, r := range ranked {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
		if s := simplify(r); s != r {
			b.WriteRune(s)
			folded++
		}
	}
	b.WriteByte('\n')
	if err := os.WriteFile(*out, []byte(b.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: %d characters, %d with a distinct simplified form, %d bytes\n", *out, len(ranked), folded, b.Len())
}

// addJapanese counts the characters of OpenCC's Traditional to Japanese
// dictionary, which the Go port ships but has no conversion for.
func addJapanese(count map[rune]int, simplified map[rune]bool) error {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/longbridgeapp/opencc").Output()
	if err != nil {
		return fmt.Errorf("locate opencc module: %w", err)
	}
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "dictionary", "JPVariants.txt"))
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		trad, variants, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		for _, r := range strings.ReplaceAll(variants, " ", "") {
			if _, known := count[r]; !known && !simplified[r] && unicode.Is(unicode.Han, r) {
				count[r] = count[[]rune(trad)[0]] / 4
			}
		}
	}
	return nil
}
