package cache

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

// TestShardedCache 验证分片缓存的路由读写、并发安全性与后台自动清理。
func TestShardedCache(t *testing.T) {
	sc := unexportedNewSharded(30*time.Millisecond, 10*time.Millisecond, 16)

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			k := "shard_key_" + strconv.Itoa(id)
			sc.Set(k, id, NoExpiration)
		}(i)
	}
	wg.Wait()

	for i := 0; i < 100; i++ {
		k := "shard_key_" + strconv.Itoa(i)
		v, found := sc.Get(k)
		if !found || v.(int) != i {
			t.Fatalf("分片读取键 %s 失败: (%v, %v)", k, v, found)
		}
	}

	// 验证分片过期清理
	sc.Set("temp_key", "soon_gone", DefaultExpiration)
	time.Sleep(60 * time.Millisecond)
	if _, found := sc.Get("temp_key"); found {
		t.Fatal("分片中的过期键应当已被清理")
	}
}

// ==================== 基准压测对比：单表锁 vs 32 分片锁 ====================
// 运行命令：
//   go test -run '^$' -bench . -benchmem ./stages/06_persist_and_sharded

// BenchmarkSingleCacheConcurrentWrite 压测：单表 Cache 多协程高并发写入不同键
func BenchmarkSingleCacheConcurrentWrite(b *testing.B) {
	tc := New(DefaultExpiration, 0)
	keys := prebuildKeys(4096)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			tc.Set(keys[i&4095], i, NoExpiration)
			i++
		}
	})
}

// BenchmarkShardedCache32ConcurrentWrite 压测：32 分片 Cache 多协程高并发写入不同键
func BenchmarkShardedCache32ConcurrentWrite(b *testing.B) {
	sc := unexportedNewSharded(DefaultExpiration, 0, 32)
	keys := prebuildKeys(4096)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			sc.Set(keys[i&4095], i, NoExpiration)
			i++
		}
	})
}

// BenchmarkSingleCacheSingleThreadGet 压测：单线程热点单键读取（观察无锁争用时单表的轻量优势）
func BenchmarkSingleCacheSingleThreadGet(b *testing.B) {
	tc := New(DefaultExpiration, 0)
	tc.Set("hotkey", "value", NoExpiration)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tc.Get("hotkey")
	}
}

// BenchmarkShardedCache32SingleThreadGet 压测：单线程热点单键读取（观察 djb33 哈希选桶带来的额外开销）
func BenchmarkShardedCache32SingleThreadGet(b *testing.B) {
	sc := unexportedNewSharded(DefaultExpiration, 0, 32)
	sc.Set("hotkey", "value", NoExpiration)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sc.Get("hotkey")
	}
}

func prebuildKeys(n int) []string {
	keys := make([]string, n)
	for i := 0; i < n; i++ {
		keys[i] = "bench_key_" + strconv.Itoa(i)
	}
	return keys
}
