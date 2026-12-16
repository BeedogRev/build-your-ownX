// 阶段 2：数据过期（惰性拦截，只拦读取不删键）
//
// 【相比阶段 1 的演进点】
//   1. 新增时长常量 NoExpiration (-1) 与 DefaultExpiration (0)。
//   2. Item 新增 Expiration int64 字段（Unix 纳秒截止时间）与 Expired() 方法。
//   3. Cache 新增 defaultExpiration 字段；New(defaultExpiration) 增加默认时长参数。
//   4. Set(k, x, d) 增加单条时长参数 d，并补齐便捷方法 SetDefault(k, x)。
//   5. Get 增加过期判断（过期即视为未命中，但暂不从 map 中物理删除）；新增 GetWithExpiration。
//
// 【核心 Go 语法点】
//   1. time.Duration：底层是 int64 纳秒，支持直接写 50 * time.Millisecond。
//   2. time.Now().Add(d).UnixNano()：计算未来截止时间的 int64 纳秒时间戳。
//   3. time.Unix(0, nano)：将 Unix 纳秒整数还原为 time.Time 结构体。
//   4. time.Time{}：time.Time 的零值，可用 t.IsZero() 判断是否为零值时间。
package cache

import "time"

const (
	// NoExpiration 表示该条目永不过期。
	NoExpiration time.Duration = -1
	// DefaultExpiration 表示使用创建 Cache 实例时指定的默认过期时长。
	DefaultExpiration time.Duration = 0
)

// Item 表示缓存中的单条记录。
type Item struct {
	Object any
	// Expiration 存绝对截止时间的 Unix 纳秒时间戳：
	//   - 0 表示永不过期；
	//   - >0 表示具体的过期截止时刻。
	Expiration int64
}

// Expired 判断该条目在当前时刻是否已经过期。
// 这里 Item 结构体很小且只读不改，使用值接收者 (item Item) 即可。
func (item Item) Expired() bool {
	if item.Expiration == 0 {
		return false
	}
	return time.Now().UnixNano() > item.Expiration
}

// Cache 是对外暴露的缓存容器。
type Cache struct {
	defaultExpiration time.Duration // [阶段 2 新增] 实例级默认过期时长
	items             map[string]Item
}

// New 创建缓存实例并设置默认过期时长（阶段 2 签名，单参数）。
// 若传入 0（DefaultExpiration），按原版约定转为 -1（默认永不过期）。
func New(defaultExpiration time.Duration) *Cache {
	if defaultExpiration == 0 {
		defaultExpiration = NoExpiration
	}
	return &Cache{
		defaultExpiration: defaultExpiration,
		items:             make(map[string]Item),
	}
}

// Set 将键值对写入缓存，并根据时长 d 计算截止时间：
//   - d == DefaultExpiration (0)：采用实例的 c.defaultExpiration；
//   - d > 0：从当前时刻起算 d 时长后过期；
//   - d < 0（如 NoExpiration）：e 保持默认值 0，表示永不过期。
func (c *Cache) Set(k string, x any, d time.Duration) {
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

// SetDefault 使用缓存实例的默认过期时长写入键值对。
func (c *Cache) SetDefault(k string, x any) {
	c.Set(k, x, DefaultExpiration)
}

// Get 查找键 k 对应的值。
// [阶段 2 升级] 若键存在但已过期，直接按“未命中”返回 (nil, false)。
// 注意：此处故意不调用 delete(c.items, k)，这样下一阶段 Get 只需加高并发的“读锁”。
func (c *Cache) Get(k string) (any, bool) {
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

// GetWithExpiration 查找键 k，同时返回它的过期截止时间 time.Time：
//   - 未命中或已过期：返回 (nil, time.Time{}, false)
//   - 命中且有过期时间：返回 (item.Object, 截止时间, true)
//   - 命中且永不过期：返回 (item.Object, time.Time{} 零值时间, true)
func (c *Cache) GetWithExpiration(k string) (any, time.Time, bool) {
	item, found := c.items[k]
	if !found {
		return nil, time.Time{}, false
	}
	if item.Expiration > 0 {
		if time.Now().UnixNano() > item.Expiration {
			return nil, time.Time{}, false
		}
		return item.Object, time.Unix(0, item.Expiration), true
	}
	return item.Object, time.Time{}, true
}

// Delete 从缓存中移除指定键 k。
func (c *Cache) Delete(k string) {
	delete(c.items, k)
}
