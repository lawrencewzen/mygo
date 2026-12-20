package gpu

import (
	"image"

	"github.com/egoist/mygo/internal/scene"
)

const (
	// MaxBlurCacheEntries bounds the number of cached blurred image textures.
	MaxBlurCacheEntries = 32
	// MaxBlurCacheBytes bounds the total RGBA byte size of cached blurred image
	// textures.
	MaxBlurCacheBytes = 32 << 20
)

// BlurKey identifies a blurred area of an image produced by blurImage.
type BlurKey struct {
	ImgID  uint64
	Area   image.Rectangle
	Down   int
	Sigma  float32
	Radius int
}

// BlurEntry holds a cached blurred image texture and its metadata.
type BlurEntry[T any] struct {
	Tex       T
	W, H      int
	Ver       uint64
	LastFrame uint64
	Bytes     int64
}

// BlurCache caches blurred image textures across frames. On a cache miss it
// reuses an unused entry belonging to the same image ID (preferring an exact
// dimension match) in place to avoid per-frame texture allocation/release churn
// during blur animations.
type BlurCache[T any] struct {
	entries map[BlurKey]*BlurEntry[T]
	Bytes   int64
}

// Len returns the number of entries currently stored in the cache.
func (c *BlurCache[T]) Len() int { return len(c.entries) }

// Lookup returns an up-to-date cached entry matching key, ver, w, and h, and
// updates its LastFrame to frame.
func (c *BlurCache[T]) Lookup(key BlurKey, ver uint64, w, h int, frame uint64, valid func(*T) bool) *BlurEntry[T] {
	if c.entries == nil {
		return nil
	}
	e, ok := c.entries[key]
	if !ok || e.Ver != ver || e.W != w || e.H != h || !valid(&e.Tex) {
		return nil
	}
	e.LastFrame = frame
	return e
}

// Acquire prepares an entry for key, ver, w, and h at frame. If an unused entry
// for the same ImgID exists (LastFrame != frame), it is moved to key and its
// texture is reused in place (preferring exact w×h matches). If the returned
// entry needs a new w×h texture allocated, needsAlloc is true and any previous
// mismatched texture has already been freed and subtracted from c.Bytes.
func (c *BlurCache[T]) Acquire(key BlurKey, ver uint64, w, h int, frame uint64, valid func(*T) bool, free func(*T)) (entry *BlurEntry[T], needsAlloc bool) {
	if c.entries == nil {
		c.entries = make(map[BlurKey]*BlurEntry[T])
	}
	entry = c.entries[key]
	// Look for an unused entry from the same image whose texture matches (w, h).
	if entry == nil || entry.W != w || entry.H != h || !valid(&entry.Tex) {
		var bestKey BlurKey
		var bestEntry *BlurEntry[T]
		bestExact := false
		for k, e := range c.entries {
			if k == key || k.ImgID != key.ImgID || e.LastFrame == frame {
				continue
			}
			exact := e.W == w && e.H == h && valid(&e.Tex)
			if bestEntry == nil ||
				(exact && !bestExact) ||
				(exact == bestExact && (e.Ver != ver && bestEntry.Ver == ver && !exact || e.LastFrame < bestEntry.LastFrame && (exact || (e.Ver != ver) == (bestEntry.Ver != ver)))) {
				bestKey, bestEntry, bestExact = k, e, exact
			}
		}
		if bestEntry != nil && (entry == nil || bestExact) {
			if entry != nil {
				c.evictEntry(key, entry, free)
			}
			delete(c.entries, bestKey)
			c.entries[key] = bestEntry
			entry = bestEntry
		}
	}
	// Evict any remaining stale-version entries of the same image not used this frame.
	for k, e := range c.entries {
		if k != key && k.ImgID == key.ImgID && e.Ver != ver && e.LastFrame != frame {
			c.evictEntry(k, e, free)
		}
	}
	if entry == nil {
		entry = &BlurEntry[T]{}
		c.entries[key] = entry
	}
	entry.Ver = ver
	entry.LastFrame = frame
	if entry.W == w && entry.H == h && valid(&entry.Tex) {
		return entry, false
	}
	if entry.Bytes > 0 {
		c.Bytes -= entry.Bytes
		if c.Bytes < 0 {
			c.Bytes = 0
		}
		entry.Bytes = 0
	}
	entry.W, entry.H = 0, 0
	free(&entry.Tex)
	return entry, true
}

// SetAllocated records that entry now owns a newly allocated w×h RGBA texture.
func (c *BlurCache[T]) SetAllocated(entry *BlurEntry[T], w, h int) {
	entry.W, entry.H = w, h
	entry.Bytes = int64(w) * int64(h) * 4
	c.Bytes += entry.Bytes
}

// Delete removes key from the cache and releases its texture.
func (c *BlurCache[T]) Delete(key BlurKey, free func(*T)) {
	if e, ok := c.entries[key]; ok {
		c.evictEntry(key, e, free)
	}
}

// Trim evicts least-recently-used entries from earlier frames until the cache
// is within MaxBlurCacheEntries and MaxBlurCacheBytes.
func (c *BlurCache[T]) Trim(keep BlurKey, frame uint64, free func(*T)) {
	for len(c.entries) > MaxBlurCacheEntries || c.Bytes > MaxBlurCacheBytes {
		var oldestKey BlurKey
		var oldestEntry *BlurEntry[T]
		for k, e := range c.entries {
			if k == keep || e.LastFrame == frame {
				continue
			}
			if oldestEntry == nil || e.LastFrame < oldestEntry.LastFrame {
				oldestKey, oldestEntry = k, e
			}
		}
		if oldestEntry == nil {
			break
		}
		c.evictEntry(oldestKey, oldestEntry, free)
	}
}

// Sweep evicts entries that have not been used for more than maxAge frames.
func (c *BlurCache[T]) Sweep(frame, maxAge uint64, free func(*T)) {
	for k, e := range c.entries {
		if frame-e.LastFrame > maxAge {
			c.evictEntry(k, e, free)
		}
	}
}

// ReleaseAll frees every texture in the cache and resets its state.
func (c *BlurCache[T]) ReleaseAll(free func(*T)) {
	for _, e := range c.entries {
		free(&e.Tex)
	}
	c.entries = nil
	c.Bytes = 0
}

func (c *BlurCache[T]) evictEntry(k BlurKey, e *BlurEntry[T], free func(*T)) {
	free(&e.Tex)
	c.Bytes -= e.Bytes
	if c.Bytes < 0 {
		c.Bytes = 0
	}
	delete(c.entries, k)
}

// CanSkipBlurDown reports whether a blur pass described by bk over an imgW×imgH
// source image can read the source directly in the horizontal blur pass,
// skipping the 1:1 downsample copy pass.
func CanSkipBlurDown(imgW, imgH int, bk scene.Backdrop) bool {
	if bk.Down != 1 || bk.Radius <= 0 || bk.Area.Min != (image.Point{}) {
		return false
	}
	w, h := bk.Size()
	return w > 0 && h > 0 && imgW >= w && imgH >= h
}
