package cache

import (
	"testing"
	"time"
)

// TestBasicOperations 同步升级阶段 1 的基础测试签名，确保旧功能未退化。
func TestBasicOperations(t *testing.T) {
	c := New(DefaultExpiration)

	c.Set("name", "beedog", DefaultExpiration)
	if v, found := c.Get("name"); !found || v.(string) != "beedog" {
		t.Fatalf("期望读到 beedog，实际得到 (%v, %v)", v, found)
	}

	c.Set("empty", nil, DefaultExpiration)
	if v, found := c.Get("empty"); !found || v != nil {
		t.Fatalf("期望读到 (nil, true)，实际得到 (%v, %v)", v, found)
	}

	c.Delete("empty")
	if _, found := c.Get("empty"); found {
		t.Fatal("删除后期望未命中")
	}
}

// TestExpiration 验证默认时长、指定时长、永久有效三种过期策略。
func TestExpiration(t *testing.T) {
	// 实例默认有效期设为 50ms
	tc := New(50 * time.Millisecond)
	tc.SetDefault("a", 1)                // 使用默认 50ms
	tc.Set("b", 2, NoExpiration)         // 永久有效
	tc.Set("c", 3, 20*time.Millisecond)  // 指定 20ms

	// 25ms 后：c 已过期，a 和 b 依然有效
	time.Sleep(25 * time.Millisecond)
	if _, found := tc.Get("c"); found {
		t.Fatal("25ms 后键 c 应当已过期")
	}
	if v, found := tc.Get("a"); !found || v.(int) != 1 {
		t.Fatal("25ms 后键 a 应当依然有效")
	}
	if v, found := tc.Get("b"); !found || v.(int) != 2 {
		t.Fatal("25ms 后永久键 b 应当依然有效")
	}

	// 验证惰性拦截：虽然 c 已过期读不出，但底层 map 中键数仍然是 3
	if len(tc.items) != 3 {
		t.Fatalf("本阶段不物理删除过期键，期望底层键数为 3，实际为 %d", len(tc.items))
	}

	// 再过 35ms（累计 60ms）：a 也过期，只有永久键 b 依然有效
	time.Sleep(35 * time.Millisecond)
	if _, found := tc.Get("a"); found {
		t.Fatal("60ms 后键 a 应当已过期")
	}
	if v, found := tc.Get("b"); !found || v.(int) != 2 {
		t.Fatal("60ms 后永久键 b 应当依然有效")
	}
}

// TestOverwriteExpiration 验证将短期键覆盖为永久键后，越过原截止时间仍可读到新值。
func TestOverwriteExpiration(t *testing.T) {
	tc := New(DefaultExpiration)
	tc.Set("k", "short", 20*time.Millisecond)
	tc.Set("k", "forever", NoExpiration)

	time.Sleep(30 * time.Millisecond)
	v, found := tc.Get("k")
	if !found || v.(string) != "forever" {
		t.Fatalf("覆盖为永久键后不应过期，实际得到 (%v, %v)", v, found)
	}
}

// TestGetWithExpiration 验证返回截止时间的三种情形。
func TestGetWithExpiration(t *testing.T) {
	tc := New(DefaultExpiration)

	// 1. 不存在的键：返回零值时间 + false
	if v, exp, found := tc.GetWithExpiration("missing"); found || v != nil || !exp.IsZero() {
		t.Fatalf("不存在的键返回值异常: (%v, %v, %v)", v, exp, found)
	}

	// 2. 永久键：返回零值时间 + true
	tc.Set("forever", "ok", NoExpiration)
	v, exp, found := tc.GetWithExpiration("forever")
	if !found || v.(string) != "ok" || !exp.IsZero() {
		t.Fatalf("永久键期望返回零值时间与 true，实际得到 (%v, %v, %v)", v, exp, found)
	}

	// 3. 有限期键：返回非零截止时间 + true；过期后返回零值时间 + false
	tc.Set("temp", 100, 40*time.Millisecond)
	v, exp, found = tc.GetWithExpiration("temp")
	if !found || v.(int) != 100 || exp.IsZero() {
		t.Fatalf("有限期键期望返回具体截止时间与 true，实际得到 (%v, %v, %v)", v, exp, found)
	}

	time.Sleep(50 * time.Millisecond)
	if v, exp, found = tc.GetWithExpiration("temp"); found || v != nil || !exp.IsZero() {
		t.Fatalf("过期后期望返回 (nil, 零时间, false)，实际得到 (%v, %v, %v)", v, exp, found)
	}
}
