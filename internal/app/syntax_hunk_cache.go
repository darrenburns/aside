package app

import "sync"

// hunkSyntaxCache holds fallback highlighting for files that cannot be lexed
// as a whole. A changed context boundary can change the meaning of every
// token in a hunk, so match the entire input on one side, including context.
type hunkSyntaxCache struct {
	mu      sync.Mutex
	entries map[syntaxSource][][]RenderedSegment
	bytes   int
}

const maxHunkCacheBytes = 8 << 20

func (c *hunkSyntaxCache) lookup(key syntaxSource) [][]RenderedSegment {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

// The worker and foreground renderer can share immutable token slices.
// Lexing and size estimation both run outside the critical section.
func (c *hunkSyntaxCache) store(key syntaxSource, lines [][]RenderedSegment) {
	size := syntaxSize(key.mode, key.text, lines)
	if size > maxHunkCacheBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; exists {
		return
	}
	if c.entries == nil || size+c.bytes > maxHunkCacheBytes {
		c.entries = make(map[syntaxSource][][]RenderedSegment)
		c.bytes = 0
	}
	c.entries[key] = lines
	c.bytes += size
}
