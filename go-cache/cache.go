package cache

type Item struct {
	Object any
}

// Cache 对外暴露的缓存容器
type Cache struct {
	items map[string]Item

	// map[KeyType]ValueType，
	// 这里 iterms 首字母小写后包内私有，防止外表调用方绕过缓存方法
	// 直接读写底层 map
}

func New() *Cache {

	return &Cache{

		items: make(map[string]Item),
	}
	// 用结构体字面量，创建一个 Cache 结构体实例
	//    结构体{
	//       字段名: 值,
	//    }

}

// Set 将键值对写入缓存写入缓存
// 如果键 k 已经存在，map 赋值直接用新 Item 覆盖旧的 Item
func (c *Cache) Set(k string, x any) {

	c.items[k] = Item{
		Object: x,
	}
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
	item, found := c.items[k]

	if !found {
		return nil, false
	}
	return item.Object, true

}

// Delete 从缓存中，移除指定键 k
// 若键不存在，内置的 delete 函数会安全地忽略，不触发报错
func (c *Cache) Delete(k string) {

	delete(c.items, k)

}
