package cache

import "testing"

// TestSetGet 验证最基本的未命中读取与写入后读取。
func TestSetGet(t *testing.T) {
	c := New()

	// 1. 读取尚未存入的键，应返回 (nil, false)
	v, found := c.Get("name")
	if found || v != nil {
		t.Fatalf("期望未命中 (nil, false)，实际得到 (%v, %v)", v, found)
	}

	// 2. 写入字符串后再读取，应返回 ("beedog", true)
	c.Set("name", "beedog")
	v, found = c.Get("name")
	if !found {
		t.Fatal("期望命中键 name，实际未命中")
	}
	// 从 any 还原为具体类型 string 进行比较（带 ok 的安全类型断言）
	str, ok := v.(string)
	if !ok || str != "beedog" {
		t.Fatalf("期望读到字符串 \"beedog\"，实际得到 (%T: %v)", v, v)
	}
}

// TestOverwrite 验证同名键覆盖写入不影响其他键。
func TestOverwrite(t *testing.T) {
	c := New()
	c.Set("name", "beedog")
	c.Set("age", 18)

	// 覆盖 "age"
	c.Set("age", 19)

	v, found := c.Get("age")
	if !found || v.(int) != 19 {
		t.Fatalf("期望 age 更新为 19，实际得到 (%v, %v)", v, found)
	}

	// 确认 "name" 未受影响
	name, found := c.Get("name")
	if !found || name.(string) != "beedog" {
		t.Fatalf("期望 name 保持 \"beedog\"，实际得到 (%v, %v)", name, found)
	}
}

// TestNilAndDelete 重点验证：存入 nil 时应算作“命中”，删除后才算“未命中”。
func TestNilAndDelete(t *testing.T) {
	c := New()

	// 存入 nil 值
	c.Set("empty", nil)
	v, found := c.Get("empty")
	if !found || v != nil {
		t.Fatalf("存入 nil 后期望得到 (nil, true)，实际得到 (%v, %v)", v, found)
	}

	// 连续删除两次不应报错
	c.Delete("empty")
	c.Delete("empty")

	v, found = c.Get("empty")
	if found || v != nil {
		t.Fatalf("删除后期望得到 (nil, false)，实际得到 (%v, %v)", v, found)
	}
}

// TestIsolation 验证不同 Cache 实例持有各自独立的底层 map。
func TestIsolation(t *testing.T) {
	c1 := New()
	c2 := New()

	c1.Set("only_in_c1", 42)
	if _, found := c2.Get("only_in_c1"); found {
		t.Fatal("实例 c2 不应读到写入 c1 的数据")
	}
}
