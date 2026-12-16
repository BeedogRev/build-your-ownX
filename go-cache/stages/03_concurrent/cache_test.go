package cache

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

// TestConcurrentDifferentKeys 启动多个 goroutine 并发写入不同键，结束后逐一核对。
func TestConcurrentDifferentKeys(t *testing.T) {
	tc := New(DefaultExpiration)
	const workers = 100

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		// 注意把循环变量 i 作为参数传给匿名函数，避免多协程共享同一变量
		go func(id int) {
			defer wg.Done()
			key := "key_" + strconv.Itoa(id)
			tc.Set(key, id, DefaultExpiration)
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		key := "key_" + strconv.Itoa(i)
		v, found := tc.Get(key)
		if !found || v.(int) != i {
			t.Fatalf("键 %s 期望读到 %d，实际得到 (%v, %v)", key, i, v, found)
		}
	}
}

// TestConcurrentSameKey 让多个 goroutine 同时对同一个热点键高频读、写、删。
// 配合 `go test -race` 运行，验证没有任何数据竞态（DATA RACE）或 map 并发崩溃。
func TestConcurrentSameKey(t *testing.T) {
	tc := New(50 * time.Millisecond)
	var wg sync.WaitGroup

	// 20 个并发写协程
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				tc.Set("hot", id, DefaultExpiration)
			}
		}(i)
	}

	// 30 个并发读协程
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				tc.Get("hot")
				tc.GetWithExpiration("hot")
			}
		}()
	}

	// 10 个并发删协程
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				tc.Delete("hot")
			}
		}()
	}

	wg.Wait()
}
