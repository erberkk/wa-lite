package ui

import (
	"image"
	"sync"

	"gioui.org/op/paint"
)

type imgEntry struct {
	op                  paint.ImageOp
	size                image.Point
	ok, failed, loading bool
	used                int // frame of last use
	bytes               int
}

// imgCache decodes images off the UI goroutine and keeps them within an entry
// and byte budget, evicting the least recently drawn.
type imgCache struct {
	mu     sync.Mutex
	m      map[string]*imgEntry
	frame  int
	limit  int // max entries
	budget int // max decoded bytes
	total  int
	inv    func()
}

func newImgCache(inv func()) *imgCache {
	return &imgCache{m: map[string]*imgEntry{}, limit: 400, budget: 16 << 20, inv: inv}
}

func (c *imgCache) nextFrame() {
	c.mu.Lock()
	c.frame++
	c.mu.Unlock()
}

// get returns the entry for key, starting load in the background the first time.
func (c *imgCache) get(key string, load func() (image.Image, error)) imgEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.m[key]
	if e == nil {
		e = &imgEntry{loading: true}
		c.m[key] = e
		go c.fill(key, e, load)
		if len(c.m) > c.limit {
			c.evict()
		}
	}
	e.used = c.frame
	return *e
}

func (c *imgCache) fill(key string, e *imgEntry, load func() (image.Image, error)) {
	img, err := load()
	c.mu.Lock()
	if err != nil || img == nil {
		e.failed = true
	} else {
		e.op = paint.NewImageOp(img)
		e.size = img.Bounds().Size()
		e.bytes = e.size.X * e.size.Y * 4
		e.ok = true
		if c.m[key] == e {
			c.total += e.bytes
		}
	}
	e.loading = false
	if c.total > c.budget {
		c.evict()
	}
	c.mu.Unlock()
	c.inv()
}

// evict drops old entries. Anything drawn in the last few frames stays:
// evicting a visible image makes it reload, which redraws, which evicts again.
func (c *imgCache) evict() {
	for len(c.m) > c.limit*3/4 || c.total > c.budget*3/4 {
		oldest, ok := "", false
		for k, e := range c.m {
			if e.loading || c.frame-e.used <= 3 {
				continue
			}
			if !ok || e.used < c.m[oldest].used {
				oldest, ok = k, true
			}
		}
		if !ok {
			return
		}
		c.total -= c.m[oldest].bytes
		delete(c.m, oldest)
	}
}
