// Command kc1train builds a model of kc1 from text, one sentence per line, on
// standard input.
//
// Models are part of the wire format: replacing one requires a new batch version.
package main

import (
	"flag"
	"io"
	"log"
	"os"
	"strings"

	"github.com/Gliese436/kc1/internal/lm"
)

func main() {
	lang := flag.String("lang", "en", "en or ja")
	size := flag.Int("n", 4096, "number of dictionary words")
	flag.Parse()
	kind, ok := map[string]lm.Kind{"en": lm.English, "ja": lm.Japanese}[*lang]
	if !ok {
		log.Fatalf("no model kind for %q", *lang)
	}
	text, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if _, err := io.WriteString(os.Stdout, lm.Train(kind, lines, *size)); err != nil {
		log.Fatal(err)
	}
}
