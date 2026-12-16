// 阶段 1：最小可用缓存（单线程 K-V 存取）
//
// 【本阶段目标】
//   只聚焦最核心的键值存取逻辑：不考虑过期时间、不加并发锁、不开后台协程。
//   实现一个能存任意类型（包括 nil）、能区分“未命中”与“存入了 nil”的内存缓存。
//
// 【核心 Go 语法点】
//   1. package cache：包名是标识符，不带 .go 后缀；同目录文件共享同一个包。
//   2. any：Go 1.18+ 内置类型，完全等价于空接口 interface{}，可接收任意类型的值。
//   3. make(map[K]V)：声明 map 后的零值是 nil，直接写入会 panic，必须先用 make 初始化。
//   4. item, found := m[k]：map 的“comma-ok”读取语法，found 为 bool 表示键是否存在。
//   5. delete(m, k)：内置删除函数，键不存在时什么也不做，不会报错。
//   6. (c *Cache)：指针接收者，确保方法操作的是同一个 Cache 实例而非拷贝副本。
package cache

// Item 表示缓存中的单条记录（导出类型，首字母大写）。
// 为什么不直接用 map[string]any，而要包一层 Item 结构体？
//   1. 为阶段 2 增加 Expiration（过期时间戳）预留扩展位，无需修改 map 的值类型；
//   2. 配合 map 的存在性检查，能干净地区分“键不存在”和“键存在但 Object 为 nil”。
type Item struct {
	Object any
}

// Cache 是对外暴露的缓存容器。
// items 首字母小写（包内私有），防止外部调用方绕过缓存方法直接读写底层 map。
type Cache struct {
	items map[string]Item
}

// New 创建并初始化一个新的缓存实例（阶段 1 简化签名，无参数）。
// 返回 *Cache（结构体指针），调用方拿到的始终是这同一个实例的引用。
func New() *Cache {
	return &Cache{
		items: make(map[string]Item),
	}
}

// Set 将键值对 (k, x) 写入缓存（阶段 1 简化签名，暂不传过期时长）。
// 如果键 k 已经存在，Go 的 map 赋值会直接用新 Item 覆盖旧 Item。
func (c *Cache) Set(k string, x any) {
	c.items[k] = Item{
		Object: x,
	}
}

// Get 根据键 k 查找缓存值。
// 返回值：
//   - 第 1 个返回值 any：存入的原始值（未命中时为 nil）；注意不要把外层包装的 Item 返回给调用方。
//   - 第 2 个返回值 bool：是否命中（true 表示命中，即使存的值本身就是 nil）。
func (c *Cache) Get(k string) (any, bool) {
	item, found := c.items[k]
	if !found {
		return nil, false
	}
	return item.Object, true
}

// Delete 从缓存中移除指定键 k。
// 若键不存在，内置的 delete 函数会安全地忽略，不会触发任何错误。
func (c *Cache) Delete(k string) {
	delete(c.items, k)
}
