// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"time"

	"github.com/tlalocweb/go-cache"
)

type Stoppable interface {
	Stop()
}

// Just like InMemCache, but with a stoppable interface
// when Stoppable items are evicted from the cache, their Stop() method is called
type InMemCacheStoppable struct {
	cache         *cache.Cache
	expiration    time.Duration
	cleanInterval time.Duration
}

type InMemCacheParamChainS struct {
	self *InMemCacheStoppable
}

func (c *InMemCacheStoppable) Flush() {
	c.cache.Flush()
}

func (c *InMemCacheStoppable) OnEvicted(key string, value interface{}) {
	v, ok := value.(Stoppable)
	if ok {
		v.Stop()
	}
}

func NewInMemCacheStoppable() *InMemCacheParamChainS {
	newcache := &InMemCacheStoppable{cache: nil}

	return &InMemCacheParamChainS{self: newcache}
}

func (c *InMemCacheParamChainS) WithExpiration(expiration time.Duration) *InMemCacheParamChainS {
	c.self.expiration = expiration
	if c.self.cleanInterval == 0 {
		c.self.cleanInterval = expiration * 2
	}
	return c
}

func (c *InMemCacheParamChainS) WithCleanInterval(cleanInterval time.Duration) *InMemCacheParamChainS {
	c.self.cleanInterval = cleanInterval
	return c
}

func (c *InMemCacheParamChainS) Start() *InMemCacheStoppable {
	if c.self.expiration == 0 {
		c.self.expiration = 5 * time.Minute
	}
	if c.self.cleanInterval == 0 {
		c.self.cleanInterval = c.self.expiration * 2
	}
	c.self.cache = cache.New(c.self.expiration, c.self.cleanInterval)
	c.self.cache.OnEvicted(c.self.OnEvicted)
	return c.self
}

func (c *InMemCacheStoppable) Set(key string, value interface{}) {
	c.cache.Set(key, value, c.expiration)
}
func (c *InMemCacheStoppable) SetAlways(key string, value interface{}) {
	c.cache.Set(key, value, cache.NoExpiration)
}

func (c *InMemCacheStoppable) Get(key string) (interface{}, bool) {
	return c.cache.Get(key)
}

func (c *InMemCacheStoppable) Del(key string) {
	c.cache.Delete(key)
}
