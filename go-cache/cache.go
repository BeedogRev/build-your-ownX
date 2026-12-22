package cache

import (
	"sync"
	"time"
)

const (
	NoExpiration      time.Duration = -1
	DefaultExpiration time.Duration = 0
)

type Item struct {
	Object     any
	Expiration int64
	// - 0 表示永不过期。 - >0 表示具体的过期截止时刻。
}

func (item Item) Expired() bool {
	if item.Expiration == 0 {
		return false
	}
	return time.Now().UnixNano() > item.Expiration
}

// Cache 对外暴露的缓存容器
type Cache struct {
	items             map[string]Item
	defaultExpiration time.Duration // 默认过期时长
	mu                sync.RWMutex  // 保护 items 的读写互斥锁

	// map[KeyType]ValueType，
	// 这里 iterms 首字母小写后包内私有，防止外表调用方绕过缓存方法
	// 直接读写底层 map
}

func New(defaultExpiration time.Duration) *Cache {

	if defaultExpiration == 0 {
		defaultExpiration = NoExpiration
	}
	return &Cache{
		defaultExpiration: defaultExpiration,
		items:             make(map[string]Item),
	}
	// 用结构体字面量，创建一个 Cache 结构体实例
	//    结构体{
	//       字段名: 值,
	//    }

}

// Set 将键值对写入缓存写入缓存
// 如果键 k 已经存在，map 赋值直接用新 Item 覆盖旧的 Item
func (c *Cache) Set(k string, x any, t time.Duration) {

	var e int64
	if t == DefaultExpiration {
		t = c.defaultExpiration
	}

	if t > 0 {
		e = time.Now().Add(t).UnixNano()
	}

	c.mu.Lock()

	c.items[k] = Item{
		Object:     x,
		Expiration: e,
	}

	c.mu.Unlock()
}

func (c *Cache) SetDefault(k string, x any) {

	c.Set(k, x, c.defaultExpiration)
}

// Get 根据键 k 来查找缓存值
// 返回值：
// 	- 第一个返回 any: 存入的原始值(未命中时为 nil)
//  - 第二个返回 bool
// 如果这个key不存在，不会报错而是返回这个类型的零值，比如 int --> 0
// 所以需要第二个值，来标记这个 key 到底在不在 map 里面

// map 索引表达式有两种求值模式：
// 1. 单值模式：`v := m[k]` → 只产生 value
// 2. 双值模式：`v, ok := m[k]` → 产生 value + 布尔标记
func (c *Cache) Get(k string) (any, bool) {

	c.mu.RLock()

	item, found := c.items[k]

	if !found {
		c.mu.RUnlock()
		return nil, false
	}
	if item.Expiration > 0 {
		if time.Now().UnixNano() > item.Expiration {
			c.mu.RUnlock()
			return nil, false
		}
	}
	c.mu.RUnlock()
	return item.Object, true

}

func (c *Cache) GetWithExpiration(k string) (any, time.Time, bool) {

	c.mu.RLock()
	item, found := c.items[k]
	if !found {
		c.mu.RUnlock()
		return nil, time.Time{}, false
	}
	if item.Expiration > 0 {
		if time.Now().UnixNano() > item.Expiration {
			c.mu.RUnlock()
			return nil, time.Time{}, false
		}
		c.mu.RUnlock()
		return item.Object, time.Unix(0, item.Expiration), true
	}
	c.mu.RUnlock()
	return item.Object, time.Time{}, true
}

// Delete 从缓存中，移除指定键 k
// 若键不存在，内置的 delete 函数会安全地忽略，不触发报错
func (c *Cache) Delete(k string) {

	c.mu.Lock()
	delete(c.items, k)
	c.mu.RUnlock()

}
