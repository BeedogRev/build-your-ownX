// 阶段 4：自动清理与生命周期（DeleteExpired + janitor + 壳芯分离）
//
// 【相比阶段 3 的演进点】
//   1. 新增 DeleteExpired()：持写锁扫描全表，物理删除所有已过期的键。
//   2. 新增 janitor（后台清洁工）：利用 time.Ticker + select 定期调用 DeleteExpired()。
//   3. 核心架构重构——“壳芯分离”：
//      - 原 Cache 改名为私有内层 cache（芯）；公开的 Cache（壳）匿名嵌入 *cache。
//      - 后台协程只持有内层 *cache，不引用外层 *Cache。
//      - 当业务代码丢弃外层 *Cache 时，GC 触发 runtime.SetFinalizer 通知 janitor 退出，避免协程与内存泄漏！
//   4. New(defaultExpiration, cleanupInterval) 升级为最终版双参数签名。
//
// 【核心 Go 语法点】
//   1. type Cache struct { *cache }：匿名嵌入（Embedding），*cache 的全部导出方法自动提升到 Cache 上。
//   2. Go 语言规范保证在 for k, v := range map 遍历期间调用 delete(map, k) 是安全的。
//   3. select { case <-ticker.C: ... case <-j.stop: ... }：多通道事件循环标准写法。
package cache

import (
	"runtime"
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

// Cache 是暴露给调用方的“外层壳”。
// 通过匿名嵌入 *cache，调用方依然可以直接写 c.Set(...) / c.Get(...)，完全无感知。
type Cache struct {
	*cache
}

// cache 是真正存放数据与绑定方法的“内层芯”（首字母小写，包外不可见）。
type cache struct {
	defaultExpiration time.Duration
	items             map[string]Item
	mu                sync.RWMutex
	janitor           *janitor // [阶段 4 新增] 后台定时清理器
}

func (c *cache) Set(k string, x any, d time.Duration) {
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

func (c *cache) set(k string, x any, d time.Duration) {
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

func (c *cache) SetDefault(k string, x any) {
	c.Set(k, x, DefaultExpiration)
}

func (c *cache) Get(k string) (any, bool) {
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

func (c *cache) GetWithExpiration(k string) (any, time.Time, bool) {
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

func (c *cache) get(k string) (any, bool) {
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

func (c *cache) Delete(k string) {
	c.mu.Lock()
	delete(c.items, k)
	c.mu.Unlock()
}

// DeleteExpired 扫描底层表，将所有已过期的条目从 map 中物理删除。
// 阶段 5 还会在此处补充删除回调收集逻辑。
func (c *cache) DeleteExpired() {
	now := time.Now().UnixNano()
	c.mu.Lock()
	for k, v := range c.items {
		if v.Expiration > 0 && now > v.Expiration {
			delete(c.items, k)
		}
	}
	c.mu.Unlock()
}

// janitor 负责在后台按固定间隔触发清理，并监听停止信号。
type janitor struct {
	Interval time.Duration
	stop     chan bool
}

// Run 在独立的后台 goroutine 中循环运行。
// 注意参数类型是内层 *cache，绝不能传外层 *Cache（否则会阻止外层被 GC 回收）。
func (j *janitor) Run(c *cache) {
	ticker := time.NewTicker(j.Interval)
	for {
		select {
		case <-ticker.C:
			c.DeleteExpired()
		case <-j.stop:
			ticker.Stop() // 释放定时器资源后退出协程
			return
		}
	}
}

// stopJanitor 在外层 *Cache 被垃圾回收时由 runtime 自动调用，通知后台协程退出。
func stopJanitor(c *Cache) {
	c.janitor.stop <- true
}

// runJanitor 创建 janitor 并使用 go 关键字启动后台清理协程。
func runJanitor(c *cache, ci time.Duration) {
	j := &janitor{
		Interval: ci,
		stop:     make(chan bool),
	}
	c.janitor = j
	go j.Run(c)
}

func newCache(de time.Duration, m map[string]Item) *cache {
	if de == 0 {
		de = NoExpiration
	}
	return &cache{
		defaultExpiration: de,
		items:             m,
	}
}

func newCacheWithJanitor(de time.Duration, ci time.Duration, m map[string]Item) *Cache {
	c := newCache(de, m)
	C := &Cache{c}
	// 仅当 cleanupInterval > 0 时才开启后台清理协程与 GC 终结器
	if ci > 0 {
		runJanitor(c, ci)
		runtime.SetFinalizer(C, stopJanitor)
	}
	return C
}

// New 创建缓存实例（最终版完整签名）：
//   - defaultExpiration：默认有效期（<=0 表示默认永不过期）
//   - cleanupInterval：后台自动清理周期（<=0 表示不启动后台清理，仅靠手动调用 DeleteExpired）
func New(defaultExpiration, cleanupInterval time.Duration) *Cache {
	items := make(map[string]Item)
	return newCacheWithJanitor(defaultExpiration, cleanupInterval, items)
}
