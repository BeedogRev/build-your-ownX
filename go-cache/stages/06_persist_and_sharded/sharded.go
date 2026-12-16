// 阶段 6.2：分片锁实验（Sharding）—— 降低高并发写锁争用
//
// 【核心设计思路】
//   单表 Cache 只有一把 sync.RWMutex，高并发大量写入不同键时，所有协程都要排队等同一把写锁。
//   shardedCache 初始化 m 个相互独立的 *cache 分片（桶）：
//     - 单键操作（Set / Get / Add / Delete 等）：先用极快的 djb33 字符串哈希对 m 取模选出一个桶，只锁那 1/m 的桶！
//     - 全表操作（DeleteExpired / Flush / Items）：循环遍历所有分片逐一执行。
//     - 生命周期管理：同样采用“外层壳 unexportedShardedCache + 内层芯 shardedCache + SetFinalizer”防止后台协程泄漏。
package cache

import (
	"crypto/rand"
	"math"
	"math/big"
	insecurerand "math/rand"
	"os"
	"runtime"
	"time"
)

// unexportedShardedCache 是用于挂载 GC Finalizer 的“外层壳”（原版作为未导出的实验特性保留）。
type unexportedShardedCache struct {
	*shardedCache
}

// shardedCache 是持有多个 *cache 分片的“内层芯”。
type shardedCache struct {
	seed    uint32          // 随机哈希种子，防止恶意构造哈希碰撞（HashDoS）
	m       uint32          // 分片（桶）总数
	cs      []*cache        // 分片切片，每个元素都是一个带独立 RWMutex 的 *cache
	janitor *shardedJanitor // 后台分片清理器
}

// djb33 是带种子混淆的轻量级字符串哈希函数，避免了标准库 hash.Hash 接口的额外开销。
func djb33(seed uint32, k string) uint32 {
	var (
		l = uint32(len(k))
		d = 5381 + seed + l
		i = uint32(0)
	)
	// 每次循环展开处理 4 个字节以提升吞吐
	if l >= 4 {
		for i < l-4 {
			d = (d * 33) ^ uint32(k[i])
			d = (d * 33) ^ uint32(k[i+1])
			d = (d * 33) ^ uint32(k[i+2])
			d = (d * 33) ^ uint32(k[i+3])
			i += 4
		}
	}
	switch l - i {
	case 1:
	case 2:
		d = (d * 33) ^ uint32(k[i])
	case 3:
		d = (d * 33) ^ uint32(k[i])
		d = (d * 33) ^ uint32(k[i+1])
	case 4:
		d = (d * 33) ^ uint32(k[i])
		d = (d * 33) ^ uint32(k[i+1])
		d = (d * 33) ^ uint32(k[i+2])
	}
	return d ^ (d >> 16)
}

// bucket 根据键 k 的哈希值路由到唯一对应的 *cache 分片。
func (sc *shardedCache) bucket(k string) *cache {
	return sc.cs[djb33(sc.seed, k)%sc.m]
}

// 以下单键方法全部直接转发给对应分片的 *cache 方法，无需重复造轮子：

func (sc *shardedCache) Set(k string, x any, d time.Duration) {
	sc.bucket(k).Set(k, x, d)
}

func (sc *shardedCache) Add(k string, x any, d time.Duration) error {
	return sc.bucket(k).Add(k, x, d)
}

func (sc *shardedCache) Replace(k string, x any, d time.Duration) error {
	return sc.bucket(k).Replace(k, x, d)
}

func (sc *shardedCache) Get(k string) (any, bool) {
	return sc.bucket(k).Get(k)
}

func (sc *shardedCache) Increment(k string, n int64) error {
	return sc.bucket(k).Increment(k, n)
}

func (sc *shardedCache) IncrementFloat(k string, n float64) error {
	return sc.bucket(k).IncrementFloat(k, n)
}

func (sc *shardedCache) Decrement(k string, n int64) error {
	return sc.bucket(k).Decrement(k, n)
}

func (sc *shardedCache) Delete(k string) {
	sc.bucket(k).Delete(k)
}

// 以下全表方法遍历所有分片依次执行：

func (sc *shardedCache) DeleteExpired() {
	for _, v := range sc.cs {
		v.DeleteExpired()
	}
}

func (sc *shardedCache) Items() []map[string]Item {
	res := make([]map[string]Item, len(sc.cs))
	for i, v := range sc.cs {
		res[i] = v.Items()
	}
	return res
}

func (sc *shardedCache) Flush() {
	for _, v := range sc.cs {
		v.Flush()
	}
}

type shardedJanitor struct {
	Interval time.Duration
	stop     chan bool
}

// Run 定期遍历所有分片清理过期条目。
// 注：原版 sharded.go 使用了无法手动关闭的 time.Tick 并延迟初始化 j.stop；
// 这里沿用阶段 4 更严谨的做法：在 runShardedJanitor 中提前初始化 stop 通道，并用 time.NewTicker + ticker.Stop() 避免定时器泄漏。
func (j *shardedJanitor) Run(sc *shardedCache) {
	ticker := time.NewTicker(j.Interval)
	for {
		select {
		case <-ticker.C:
			sc.DeleteExpired()
		case <-j.stop:
			ticker.Stop()
			return
		}
	}
}

func stopShardedJanitor(sc *unexportedShardedCache) {
	sc.janitor.stop <- true
}

func runShardedJanitor(sc *shardedCache, ci time.Duration) {
	j := &shardedJanitor{
		Interval: ci,
		stop:     make(chan bool),
	}
	sc.janitor = j
	go j.Run(sc)
}

func newShardedCache(n int, de time.Duration) *shardedCache {
	max := big.NewInt(0).SetUint64(uint64(math.MaxUint32))
	rnd, err := rand.Int(rand.Reader, max)
	var seed uint32
	if err != nil {
		os.Stderr.Write([]byte("WARNING: go-cache's newShardedCache failed to read from the system CSPRNG. Continuing with an insecure seed.\n"))
		seed = insecurerand.Uint32()
	} else {
		seed = uint32(rnd.Uint64())
	}

	sc := &shardedCache{
		seed: seed,
		m:    uint32(n),
		cs:   make([]*cache, n),
	}
	for i := 0; i < n; i++ {
		sc.cs[i] = &cache{
			defaultExpiration: de,
			items:             map[string]Item{},
		}
	}
	return sc
}

func unexportedNewSharded(defaultExpiration, cleanupInterval time.Duration, shards int) *unexportedShardedCache {
	if defaultExpiration == 0 {
		defaultExpiration = NoExpiration
	}
	sc := newShardedCache(shards, defaultExpiration)
	SC := &unexportedShardedCache{sc}
	if cleanupInterval > 0 {
		runShardedJanitor(sc, cleanupInterval)
		runtime.SetFinalizer(SC, stopShardedJanitor)
	}
	return SC
}
