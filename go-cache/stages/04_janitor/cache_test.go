package cache

import (
	"testing"
	"time"
)

// TestDeleteExpiredManual 验证禁用后台清理（cleanupInterval = 0）时，手动调用 DeleteExpired 的效果。
func TestDeleteExpiredManual(t *testing.T) {
	tc := New(DefaultExpiration, 0)
	tc.Set("temp1", 1, 20*time.Millisecond)
	tc.Set("temp2", 2, 20*time.Millisecond)
	tc.Set("forever", 3, NoExpiration)

	time.Sleep(30 * time.Millisecond)

	// 手动清理前：过期键依然占用底层 map
	tc.mu.RLock()
	beforeCount := len(tc.items)
	tc.mu.RUnlock()
	if beforeCount != 3 {
		t.Fatalf("手动清理前期望底层键数为 3，实际为 %d", beforeCount)
	}

	// 执行一次清理
	tc.DeleteExpired()

	tc.mu.RLock()
	afterCount := len(tc.items)
	tc.mu.RUnlock()
	if afterCount != 1 {
		t.Fatalf("手动清理后期望只剩 1 个永久键，实际剩余 %d", afterCount)
	}
	if v, found := tc.Get("forever"); !found || v.(int) != 3 {
		t.Fatal("永久键不应被清理")
	}
}

// TestJanitorAutoCleanup 验证启用后台 janitor 时，过期键会被自动从底层 map 移除。
func TestJanitorAutoCleanup(t *testing.T) {
	// 默认有效期 20ms，每 10ms 后台自动扫描清理一次
	tc := New(20*time.Millisecond, 10*time.Millisecond)
	tc.SetDefault("a", "1")
	tc.SetDefault("b", "2")
	tc.Set("keep", "ok", NoExpiration)

	// 等待过期并经历至少 2~3 轮后台清理
	time.Sleep(60 * time.Millisecond)

	// 注意：因为后台 janitor 协程也在并发访问 tc.items，测试读取 len(tc.items) 时必须加读锁！
	tc.mu.RLock()
	remaining := len(tc.items)
	tc.mu.RUnlock()

	if remaining != 1 {
		t.Fatalf("期望后台 janitor 自动清理过期键后只剩 1 个永久键，实际剩余 %d", remaining)
	}
	if v, found := tc.Get("keep"); !found || v.(string) != "ok" {
		t.Fatal("永久键 keep 应当保留")
	}
}
