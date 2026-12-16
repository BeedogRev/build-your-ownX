package cache

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestAddReplace 验证 Add 与 Replace 的条件语义、过期键处理及并发唯一性。
func TestAddReplace(t *testing.T) {
	tc := New(DefaultExpiration, 0)

	// 1. 空缓存时 Replace 应失败，Add 应成功
	if err := tc.Replace("k", "v1", DefaultExpiration); err == nil {
		t.Fatal("键不存在时 Replace 应当返回错误")
	}
	if err := tc.Add("k", "v1", 20*time.Millisecond); err != nil {
		t.Fatalf("键不存在时 Add 应当成功: %v", err)
	}

	// 2. 键未过期时再次 Add 应失败，Replace 应成功
	if err := tc.Add("k", "v2", DefaultExpiration); err == nil {
		t.Fatal("键未过期时再次 Add 应当失败")
	}
	if err := tc.Replace("k", "v2", 20*time.Millisecond); err != nil {
		t.Fatalf("键未过期时 Replace 应当成功: %v", err)
	}

	// 3. 过期后：Replace 应失败，Add 应成功
	time.Sleep(30 * time.Millisecond)
	if err := tc.Replace("k", "v3", DefaultExpiration); err == nil {
		t.Fatal("键过期后 Replace 应当失败")
	}
	if err := tc.Add("k", "v3", NoExpiration); err != nil {
		t.Fatalf("键过期后 Add 应当成功: %v", err)
	}

	// 4. 50 个协程并发 Add 同一个永久键，必须有且仅有 1 次成功
	var successCount int32
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if err := tc.Add("once_lock", id, NoExpiration); err == nil {
				atomic.AddInt32(&successCount, 1)
			}
		}(i)
	}
	wg.Wait()
	if successCount != 1 {
		t.Fatalf("并发 Add 期望恰好成功 1 次，实际成功 %d 次", successCount)
	}
}

// TestIncrementDecrement 验证并发原子累加、严格类型检查与错误分支。
func TestIncrementDecrement(t *testing.T) {
	tc := New(DefaultExpiration, 0)
	tc.Set("cnt", 0, NoExpiration)

	// 1. 50 个协程各累加 10 次，验证无丢失更新
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if err := tc.Increment("cnt", 1); err != nil {
					t.Errorf("Increment 意外失败: %v", err)
				}
			}
		}()
	}
	wg.Wait()

	if v, _ := tc.Get("cnt"); v.(int) != 500 {
		t.Fatalf("并发累加期望 500，实际得到 %v", v)
	}

	// 2. 具名类型方法严格匹配类型：对 int64 调用 IncrementInt 必须失败且原值不变
	tc.Set("i64", int64(10), NoExpiration)
	if _, err := tc.IncrementInt("i64", 5); err == nil {
		t.Fatal("对 int64 调用 IncrementInt 期望报错")
	}
	nv, err := tc.IncrementInt64("i64", 5)
	if err != nil || nv != 15 {
		t.Fatalf("IncrementInt64 期望返回 (15, nil)，实际得到 (%d, %v)", nv, err)
	}

	// 3. 浮点与减法验证
	tc.Set("flt", float64(2.5), NoExpiration)
	if err := tc.IncrementFloat("flt", 1.5); err != nil {
		t.Fatalf("IncrementFloat 失败: %v", err)
	}
	if fv, err := tc.DecrementFloat64("flt", 1.0); err != nil || fv != 3.0 {
		t.Fatalf("DecrementFloat64 期望返回 (3.0, nil)，实际得到 (%v, %v)", fv, err)
	}
}

// TestItemsCountFlush 验证快照隔离、过期未清理时的计数差异与清空。
func TestItemsCountFlush(t *testing.T) {
	tc := New(DefaultExpiration, 0)
	tc.Set("valid", 1, NoExpiration)
	tc.Set("expired", 2, 20*time.Millisecond)

	time.Sleep(30 * time.Millisecond)

	// ItemCount 统计底层总键数 (2)，Items 只导出未过期条目 (1)
	if tc.ItemCount() != 2 {
		t.Fatalf("ItemCount 期望 2，实际 %d", tc.ItemCount())
	}
	snap := tc.Items()
	if len(snap) != 1 {
		t.Fatalf("Items 快照期望 1 条有效记录，实际 %d", len(snap))
	}

	// 篡改返回的快照 map 不应影响原缓存
	delete(snap, "valid")
	if _, found := tc.Get("valid"); !found {
		t.Fatal("修改快照不应影响缓存原表")
	}

	tc.Flush()
	if tc.ItemCount() != 0 {
		t.Fatalf("Flush 后期望计数为 0，实际 %d", tc.ItemCount())
	}
}

// TestOnEvicted 验证淘汰回调触发时机，并重点测试在回调中反向访问缓存不会死锁！
func TestOnEvicted(t *testing.T) {
	tc := New(DefaultExpiration, 0)
	evicted := make(map[string]any)

	tc.OnEvicted(func(k string, v any) {
		// 故意在回调内部调用缓存的读方法：如果 Delete 没先 Unlock 就调回调，这里会当场死锁！
		tc.Get("probe_no_deadlock")
		evicted[k] = v
	})

	// 1. Set 覆盖不应触发回调
	tc.Set("a", 1, NoExpiration)
	tc.Set("a", 2, NoExpiration)
	if len(evicted) != 0 {
		t.Fatal("Set 覆盖写入不应触发 OnEvicted")
	}

	// 2. 手动 Delete 触发回调
	tc.Delete("a")
	if evicted["a"] != 2 {
		t.Fatalf("Delete 后期望回调记录 a=2，实际 %v", evicted)
	}

	// 3. DeleteExpired 触发回调
	tc.Set("exp", "bye", 20*time.Millisecond)
	time.Sleep(30 * time.Millisecond)
	tc.DeleteExpired()
	if evicted["exp"] != "bye" {
		t.Fatalf("DeleteExpired 后期望回调记录 exp=bye，实际 %v", evicted)
	}

	// 4. Flush 与 OnEvicted(nil) 不应触发回调
	tc.Set("f", 99, NoExpiration)
	tc.Flush()
	if _, ok := evicted["f"]; ok {
		t.Fatal("Flush 不应触发 OnEvicted")
	}

	tc.OnEvicted(nil)
	tc.Set("silent", 1, NoExpiration)
	tc.Delete("silent")
	if _, ok := evicted["silent"]; ok {
		t.Fatal("OnEvicted(nil) 禁用后不应再触发回调")
	}
}
