// 阶段 3：并发安全（读写锁 sync.RWMutex 与无锁内部方法）
//
// 【相比阶段 2 的演进点】
//   1. Cache 新增 mu sync.RWMutex 字段，由缓存内部统一保护 items map。
//   2. 读方法（Get / GetWithExpiration）加读锁 RLock / RUnlock，允许多协程并发读。
//   3. 写方法（Set / Delete）加写锁 Lock / Unlock，确保修改时独占互斥。
//   4. 抽出无锁内部方法 set / get（假定调用方已持锁），为阶段 5 复合原子操作做准备。
//
// 【核心 Go 语法点】
//   1. sync.RWMutex 零值直接可用，无需在 New 中初始化；含锁结构体严禁值拷贝，接收者必须是指针 *Cache。
//   2. Go 的锁不可重入：同一协程持锁期间不能再调用内部也会加锁的方法，否则立即死锁！
//   3. 手动 Unlock 时，务必确认每一个提前 return 的分支前都释放了锁。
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
}

func (item Item) Expired() bool {
	if item.Expiration == 0 {
		return false
	}
	return time.Now().UnixNano() > item.Expiration
}

type Cache struct {
	defaultExpiration time.Duration
	items             map[string]Item
	mu                sync.RWMutex // [阶段 3 新增] 保护 items 的读写互斥锁
}

func New(defaultExpiration time.Duration) *Cache {
	if defaultExpiration == 0 {
		defaultExpiration = NoExpiration
	}
	return &Cache{
		defaultExpiration: defaultExpiration,
		items:             make(map[string]Item),
	}
}

// Set 并发安全地写入键值对。
// 小技巧：时间戳计算不访问共享 map，放在 Lock() 之前执行可以缩短持锁时间。
func (c *Cache) Set(k string, x any, d time.Duration) {
	var e int64
	if d == DefaultExpiration {
		d = c.defaultExpiration
	}
	if d > 0 {
		e = time.Now().Add(d).UnixNano()
	}
	c.mu.Lock()
	c.items[k] = Item{
		Object:     x,
		Expiration: e,
	}
	c.mu.Unlock()
}

// set 是内部无锁写入方法（首字母小写）。
// 调用前提：外层调用者必须已经持有了写锁 c.mu.Lock()！
func (c *Cache) set(k string, x any, d time.Duration) {
	var e int64
	if d == DefaultExpiration {
		d = c.defaultExpiration
	}
	if d > 0 {
		e = time.Now().Add(d).UnixNano()
	}
	c.items[k] = Item{
		Object:     x,
		Expiration: e,
	}
}

func (c *Cache) SetDefault(k string, x any) {
	c.Set(k, x, DefaultExpiration)
}

// Get 并发安全地读取键值（使用读锁 RLock，多个读请求可同时进入）。
// 注意检查全部 3 条 return 路径，每条都在返回前调用了 RUnlock()。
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

// GetWithExpiration 并发安全地读取键值及其截止时间。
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

// get 是内部无锁读取方法（首字母小写）。
// 调用前提：外层调用者必须已经持有了读锁或写锁！
func (c *Cache) get(k string) (any, bool) {
	item, found := c.items[k]
	if !found {
		return nil, false
	}
	if item.Expiration > 0 {
		if time.Now().UnixNano() > item.Expiration {
			return nil, false
		}
	}
	return item.Object, true
}

// Delete 并发安全地删除指定键（修改 map 必须用写锁 Lock）。
func (c *Cache) Delete(k string) {
	c.mu.Lock()
	delete(c.items, k)
	c.mu.Unlock()
}
