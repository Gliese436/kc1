package lm

import (
	"slices"
	"unicode/utf8"
)

// trieNode is one node in the compact CSR (Compressed Sparse Row) rune trie.
// 8 bytes per node: fits densely in L1/L2 cache.
type trieNode struct {
	edgeStart uint32
	edgeLen   uint16
	sym       int32 // token index, or -1 (notToken)
}

// trieEdge is one outgoing rune transition, sorted by rune within each node.
type trieEdge struct {
	r    rune
	next int32
}

// trie is a cache-friendly, zero-allocation CSR rune trie.
// Root ASCII transitions use a direct 128-entry table; non-root nodes typically
// have 1-3 children stored contiguously in a single cache line.
type trie struct {
	rootASCII [128]int32
	nodes     []trieNode
	edges     []trieEdge
	// Flat lookup for root non-ASCII runes (compact open-addressed table of root children only).
	rootMap  []trieEdge // r == 0 means empty
	rootMask uint32
}

// buildTrie builds a compact CSR trie from tokens in O(total runes).
func buildTrie(tokens []string) (tr *trie, maxRunes int) {
	type buildEdge struct {
		r    rune
		next int32
	}
	type buildNode struct {
		sym   int32
		edges []buildEdge
	}
	est := max(64, len(tokens)*2)
	bnodes := make([]buildNode, 1, est)
	bnodes[0].sym = notToken
	var rootASCII [128]int32
	rootNonASCII := make(map[rune]int32, 256)

	for sym, tok := range tokens {
		node := int32(0)
		runes := 0
		for i := 0; i < len(tok); {
			r, w := utf8.DecodeRuneInString(tok[i:])
			i += w
			runes++
			if node == 0 {
				if uint32(r) < 128 {
					next := rootASCII[r]
					if next == 0 {
						next = int32(len(bnodes))
						bnodes = append(bnodes, buildNode{sym: notToken})
						rootASCII[r] = next
					}
					node = next
					continue
				}
				next := rootNonASCII[r]
				if next == 0 {
					next = int32(len(bnodes))
					bnodes = append(bnodes, buildNode{sym: notToken})
					rootNonASCII[r] = next
				}
				node = next
				continue
			}
			// Search existing edges of node (usually 0..3 edges).
			edges := bnodes[node].edges
			next := int32(0)
			for _, e := range edges {
				if e.r == r {
					next = e.next
					break
				}
			}
			if next == 0 {
				next = int32(len(bnodes))
				bnodes = append(bnodes, buildNode{sym: notToken})
				bnodes[node].edges = append(bnodes[node].edges, buildEdge{r: r, next: next})
			}
			node = next
		}
		bnodes[node].sym = int32(sym)
		if runes > maxRunes {
			maxRunes = runes
		}
	}

	// Flatten into compact CSR arrays.
	totalEdges := 0
	for i := 1; i < len(bnodes); i++ {
		totalEdges += len(bnodes[i].edges)
	}
	nodes := make([]trieNode, len(bnodes))
	edges := make([]trieEdge, 0, totalEdges)
	nodes[0].sym = bnodes[0].sym
	for i := 1; i < len(bnodes); i++ {
		bn := &bnodes[i]
		start := uint32(len(edges))
		if len(bn.edges) > 1 {
			slices.SortFunc(bn.edges, func(a, b buildEdge) int {
				if a.r < b.r {
					return -1
				}
				if a.r > b.r {
					return 1
				}
				return 0
			})
		}
		for _, e := range bn.edges {
			edges = append(edges, trieEdge{r: e.r, next: e.next})
		}
		nodes[i] = trieNode{
			edgeStart: start,
			edgeLen:   uint16(len(bn.edges)),
			sym:       bn.sym,
		}
	}

	// Build tiny power-of-2 open-addressed table for root non-ASCII runes only.
	t := &trie{
		rootASCII: rootASCII,
		nodes:     nodes,
		edges:     edges,
	}
	if len(rootNonASCII) > 0 {
		sz := 16
		for sz < len(rootNonASCII)*3 {
			sz <<= 1
		}
		t.rootMap = make([]trieEdge, sz)
		t.rootMask = uint32(sz - 1)
		for r, next := range rootNonASCII {
			h := (uint32(r) * 0x9e3779b1) >> 16
			for idx := h & t.rootMask; ; idx = (idx + 1) & t.rootMask {
				if t.rootMap[idx].r == 0 {
					t.rootMap[idx] = trieEdge{r: r, next: next}
					break
				}
			}
		}
	}
	return t, maxRunes
}

// step advances from node along rune r, returning 0 if no transition exists.
func (t *trie) step(node int32, r rune) int32 {
	if node == 0 {
		if uint32(r) < 128 {
			return t.rootASCII[r]
		}
		if len(t.rootMap) == 0 {
			return 0
		}
		h := (uint32(r) * 0x9e3779b1) >> 16
		for idx := h & t.rootMask; ; idx = (idx + 1) & t.rootMask {
			e := t.rootMap[idx]
			if e.r == r {
				return e.next
			}
			if e.r == 0 {
				return 0
			}
		}
	}
	nd := t.nodes[node]
	n := int(nd.edgeLen)
	if n == 0 {
		return 0
	}
	es := t.edges[nd.edgeStart : nd.edgeStart+uint32(n)]
	if n <= 8 {
		for i := 0; i < n; i++ {
			if es[i].r == r {
				return es[i].next
			}
			if es[i].r > r {
				return 0
			}
		}
		return 0
	}
	lo, hi := 0, n
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if es[mid].r < r {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < n && es[lo].r == r {
		return es[lo].next
	}
	return 0
}

func (t *trie) symAt(node int32) int32 {
	return t.nodes[node].sym
}

// lookup returns the token symbol for s, if s is a token in the trie.
func (t *trie) lookup(s string) (int, bool) {
	node := int32(0)
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		node = t.step(node, r)
		if node == 0 {
			return 0, false
		}
	}
	sym := int(t.nodes[node].sym)
	return sym, sym != notToken
}
