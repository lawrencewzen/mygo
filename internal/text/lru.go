package text

// lruEntry is a node in lruMap's intrusive doubly-linked list, ordered from
// oldest (head) to newest (tail).
type lruEntry[K comparable, V any] struct {
	key        K
	val        V
	prev, next *lruEntry[K, V]
}

// lruMap is a bounded least-recently-used map with O(1) lookup, update, and
// eviction of the oldest entry. Not safe for concurrent use without external
// locking (System.mu).
type lruMap[K comparable, V any] struct {
	m      map[K]*lruEntry[K, V]
	oldest *lruEntry[K, V]
	newest *lruEntry[K, V]
	limit  int
}

func newLRUMap[K comparable, V any](limit int) lruMap[K, V] {
	return lruMap[K, V]{
		m:     make(map[K]*lruEntry[K, V]),
		limit: limit,
	}
}

func (c *lruMap[K, V]) len() int { return len(c.m) }

func (c *lruMap[K, V]) get(k K) (V, bool) {
	if c.m == nil {
		var zero V
		return zero, false
	}
	e, ok := c.m[k]
	if !ok {
		var zero V
		return zero, false
	}
	c.touch(e)
	return e.val, true
}

// put inserts or updates k->v. When inserting past limit, it evicts the oldest
// entry and returns its key, value, and evicted=true.
func (c *lruMap[K, V]) put(k K, v V) (evictedKey K, evictedVal V, evicted bool) {
	if c.m == nil {
		c.m = make(map[K]*lruEntry[K, V])
	}
	if e, ok := c.m[k]; ok {
		e.val = v
		c.touch(e)
		return evictedKey, evictedVal, false
	}
	if c.limit > 0 && len(c.m) >= c.limit && c.oldest != nil {
		old := c.oldest
		evictedKey, evictedVal, evicted = old.key, old.val, true
		c.unlink(old)
		delete(c.m, old.key)
		// Reuse node allocation.
		old.key, old.val = k, v
		c.append(old)
		c.m[k] = old
		return evictedKey, evictedVal, true
	}
	e := &lruEntry[K, V]{key: k, val: v}
	c.append(e)
	c.m[k] = e
	return evictedKey, evictedVal, false
}

func (c *lruMap[K, V]) delete(k K) (V, bool) {
	if c.m == nil {
		var zero V
		return zero, false
	}
	e, ok := c.m[k]
	if !ok {
		var zero V
		return zero, false
	}
	c.unlink(e)
	delete(c.m, k)
	return e.val, true
}

func (c *lruMap[K, V]) deleteIf(fn func(K, V) bool) {
	if c.m == nil {
		return
	}
	for e := c.oldest; e != nil; {
		next := e.next
		if fn(e.key, e.val) {
			c.unlink(e)
			delete(c.m, e.key)
		}
		e = next
	}
}

func (c *lruMap[K, V]) forEach(fn func(K, V)) {
	for e := c.oldest; e != nil; e = e.next {
		fn(e.key, e.val)
	}
}

func (c *lruMap[K, V]) evictOldest() (K, V, bool) {
	if c.oldest == nil {
		var zk K
		var zv V
		return zk, zv, false
	}
	old := c.oldest
	c.unlink(old)
	delete(c.m, old.key)
	return old.key, old.val, true
}

func (c *lruMap[K, V]) clear() {
	clear(c.m)
	c.oldest, c.newest = nil, nil
}

func (c *lruMap[K, V]) touch(e *lruEntry[K, V]) {
	if e == c.newest {
		return
	}
	c.unlink(e)
	c.append(e)
}

func (c *lruMap[K, V]) append(e *lruEntry[K, V]) {
	e.prev, e.next = c.newest, nil
	if c.newest != nil {
		c.newest.next = e
	} else {
		c.oldest = e
	}
	c.newest = e
}

func (c *lruMap[K, V]) unlink(e *lruEntry[K, V]) {
	if e.prev != nil {
		e.prev.next = e.next
	} else {
		c.oldest = e.next
	}
	if e.next != nil {
		e.next.prev = e.prev
	} else {
		c.newest = e.prev
	}
	e.prev, e.next = nil, nil
}
