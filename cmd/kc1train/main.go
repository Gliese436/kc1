// Command kc1train builds a model of kc1 from text, one sentence per line, on
// standard input.
//
//	kc1train -raw ac00:14 -n 4096 -classes 8 < ko.txt > models/ko.txt
//
// With -dev it writes no model. It reports how well each combination of the
// comma-separated -n, -runes, -min and -classes does on the sentences of that file.
//
// Models are part of the wire format: replacing one requires a new batch version.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/Gliese436/kc1/internal/lm"
)

func main() {
	kindName := flag.String("kind", "letters", "letters or kana")
	sizes := flag.String("n", "4096", "number of dictionary words")
	runes := flag.String("runes", "12", "longest word, in characters")
	mins := flag.String("min", "20", "least number of times a word occurs")
	classes := flag.String("classes", "4", "number of classes of preceding characters")
	raw := flag.String("raw", "0:0", "window for characters outside the dictionary: first code point in hex, and bits")
	dev := flag.String("dev", "", "file of sentences to compare settings on")
	flag.Parse()

	kind, err := lm.ParseKind(*kindName)
	if err != nil {
		log.Fatal(err)
	}
	opt := lm.Options{Kind: kind}
	if _, err := fmt.Sscanf(*raw, "%x:%d", &opt.RawFirst, &opt.RawBits); err != nil {
		log.Fatalf("bad -raw: %v", err)
	}
	text, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	lines := split(string(text))

	if *dev == "" {
		opt.Size, opt.MaxRunes, opt.MinCount = ints(*sizes)[0], ints(*runes)[0], ints(*mins)[0]
		if _, err := io.WriteString(os.Stdout, lm.NewTrainer(opt, lines).Finish(ints(*classes)[0]).String()); err != nil {
			log.Fatal(err)
		}
		return
	}

	data, err := os.ReadFile(*dev)
	if err != nil {
		log.Fatal(err)
	}
	devLines := split(string(data))
	plain := 0
	for _, line := range devLines {
		plain += len(line)
	}
	for _, opt.Size = range ints(*sizes) {
		for _, opt.MaxRunes = range ints(*runes) {
			for _, opt.MinCount = range ints(*mins) {
				t := lm.NewTrainer(opt, lines)
				for _, c := range ints(*classes) {
					m := t.Finish(c)
					fmt.Printf("kind=%s n=%d runes=%d min=%d classes=%d saved=%.2f%% file=%dKB\n", *kindName, opt.Size, opt.MaxRunes, opt.MinCount, c,
						100-100*float64(m.Bytes(devLines))/float64(plain), len(m.String())>>10)
				}
			}
		}
	}
}

func split(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }

func ints(s string) []int {
	var out []int
	for f := range strings.SplitSeq(s, ",") {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 {
			log.Fatalf("bad number %q", f)
		}
		out = append(out, n)
	}
	return out
}
