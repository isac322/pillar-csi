package runtimepaths

import "sync"

// ProbeCache stores string entries keyed by non-empty names.
type ProbeCache struct {
	mu    sync.Mutex
	items map[string]string
}

func (c *ProbeCache) LookupOrSet(key string, val *string) string {
	if key == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.items[key]; ok {
		return existing
	}
	if val == nil {
		return ""
	}
	if c.items == nil {
		c.items = make(map[string]string)
	}
	c.items[key] = *val
	return *val
}
