package runtimepaths

import "sync"

type ProbeCache struct {
	mu    sync.Mutex
	items map[string]*string
}

func (c *ProbeCache) LookupOrSet(key string, val *string) string {
	c.mu.Lock()
	if key == "" {
		return ""
	}
	defer c.mu.Unlock()
	if existing, ok := c.items[key]; ok {
		return *existing
	}
	c.items[key] = val
	return *val
}
