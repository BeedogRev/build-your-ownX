package cache

import (
	"bytes"
	"encoding/gob"
	"path/filepath"
	"testing"
	"time"
)

type testProfile struct {
	Name  string
	Level int
}

// TestNewFrom 验证通过 Items() 快照导出并用 NewFrom 无损恢复缓存。
func TestNewFrom(t *testing.T) {
	c1 := New(DefaultExpiration, 0)
	c1.Set("forever", "keep", NoExpiration)
	c1.Set("short", "gone", 20*time.Millisecond)

	time.Sleep(30 * time.Millisecond)

	// Items() 会自动过滤掉已过期的 short
	exported := c1.Items()
	c2 := NewFrom(DefaultExpiration, 0, exported)

	if v, found := c2.Get("forever"); !found || v.(string) != "keep" {
		t.Fatalf("NewFrom 恢复后期望读到 forever=keep，实际 (%v, %v)", v, found)
	}
	if _, found := c2.Get("short"); found {
		t.Fatal("已过期的键不应出现在恢复后的缓存中")
	}
}

// TestGobSaveAndLoad 验证内存缓冲区的 Gob 序列化、同名有效键保护与过期键覆盖。
func TestGobSaveAndLoad(t *testing.T) {
	// 自定义结构体在反序列化前也需向 gob 注册
	gob.Register(testProfile{})

	src := New(DefaultExpiration, 0)
	src.Set("user", testProfile{Name: "beedog", Level: 7}, NoExpiration)
	src.Set("conflict", "from_disk", NoExpiration)
	src.Set("will_expire", 123, 20*time.Millisecond)

	var buf bytes.Buffer
	if err := src.Save(&buf); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	// 等待 will_expire 超过它的截止时间戳
	time.Sleep(30 * time.Millisecond)

	dst := New(DefaultExpiration, 0)
	// 目标缓存里预先存在有效的同名键 "conflict"，以及已过期的同名键 "user"
	dst.Set("conflict", "live_in_memory", NoExpiration)
	dst.Set("user", testProfile{Name: "stale", Level: 1}, 1*time.Millisecond)
	time.Sleep(5 * time.Millisecond)

	if err := dst.Load(&buf); err != nil {
		t.Fatalf("Load 失败: %v", err)
	}

	// 1. 目标缓存中未过期的同名键必须保留，不被覆盖
	if v, _ := dst.Get("conflict"); v.(string) != "live_in_memory" {
		t.Fatalf("Load 不应覆盖当前仍有效的同名键，实际得到 %v", v)
	}

	// 2. 目标缓存中已过期的同名键应被新加载的数据更新
	u, found := dst.Get("user")
	if !found || u.(testProfile).Name != "beedog" {
		t.Fatalf("期望加载出自定义结构体 beedog，实际得到 (%v, %v)", u, found)
	}

	// 3. 保存时未过期、但加载时已越过截止时间的键，Get 应当未命中
	if _, found := dst.Get("will_expire"); found {
		t.Fatal("加载前已过期的键不应被 Get 命中")
	}
}

// TestSaveAndLoadFile 验证真实文件读写的包装方法。
func TestSaveAndLoadFile(t *testing.T) {
	fpath := filepath.Join(t.TempDir(), "cache.gob")

	c1 := New(DefaultExpiration, 0)
	c1.Set("lang", "golang", NoExpiration)
	if err := c1.SaveFile(fpath); err != nil {
		t.Fatalf("SaveFile 失败: %v", err)
	}

	c2 := New(DefaultExpiration, 0)
	if err := c2.LoadFile(fpath); err != nil {
		t.Fatalf("LoadFile 失败: %v", err)
	}
	if v, found := c2.Get("lang"); !found || v.(string) != "golang" {
		t.Fatalf("LoadFile 恢复后期望读到 golang，实际 (%v, %v)", v, found)
	}
}

// TestSaveUnserializable 验证存入 chan 等不可序列化类型时，Save 能捕获 panic 并返回 error。
func TestSaveUnserializable(t *testing.T) {
	tc := New(DefaultExpiration, 0)
	tc.Set("bad_chan", make(chan int), NoExpiration)

	var buf bytes.Buffer
	if err := tc.Save(&buf); err == nil {
		t.Fatal("存入 chan 后调用 Save 期望捕获 panic 并返回 error，实际返回了 nil")
	}
}
