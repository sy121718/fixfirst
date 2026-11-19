package datacache_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"mygo-seo/internal/datacache"
	"mygo-seo/internal/localdb"
)

// newStore 使用临时 SQLite 文件创建缓存，同时验证 localdb 迁移后 api_cache 表存在。
func newStore(t *testing.T) *datacache.Store {
	t.Helper()
	db, err := localdb.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var name string
	if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name='api_cache'`).Scan(&name); err != nil {
		t.Fatalf("迁移后缺少 api_cache 表: %v", err)
	}
	return datacache.New(db)
}

func TestGetMissing(t *testing.T) {
	store := newStore(t)
	payload, fetchedAt, ok, err := store.Get(context.Background(), "missing")
	if err != nil {
		t.Fatalf("读取缺失 key 出错: %v", err)
	}
	if ok {
		t.Fatal("缺失 key 应返回 ok=false")
	}
	if payload != nil || !fetchedAt.IsZero() {
		t.Fatalf("缺失 key 应返回空值，得到 payload=%q fetchedAt=%v", payload, fetchedAt)
	}
}

func TestPutAndGet(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	at := time.Unix(1700000000, 123456789)
	payload := []byte(`{"hello":"world"}`)
	if err := store.Put(ctx, "k1", payload, at); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	got, gotAt, ok, err := store.Get(ctx, "k1")
	if err != nil || !ok {
		t.Fatalf("读取失败: ok=%v err=%v", ok, err)
	}
	if string(got) != string(payload) {
		t.Fatalf("payload = %q，期望 %q", got, payload)
	}
	if !gotAt.Equal(at) {
		t.Fatalf("fetchedAt = %v，期望 %v", gotAt, at)
	}
}

func TestPutOverwrites(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	first := time.Unix(1700000000, 0)
	second := time.Unix(1700000100, 42)
	if err := store.Put(ctx, "k", []byte("v1"), first); err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	if err := store.Put(ctx, "k", []byte("v2"), second); err != nil {
		t.Fatalf("覆盖写入失败: %v", err)
	}
	got, gotAt, ok, err := store.Get(ctx, "k")
	if err != nil || !ok {
		t.Fatalf("读取失败: ok=%v err=%v", ok, err)
	}
	if string(got) != "v2" {
		t.Fatalf("payload = %q，期望 v2", got)
	}
	if !gotAt.Equal(second) {
		t.Fatalf("fetchedAt = %v，期望 %v", gotAt, second)
	}
}

func TestDelete(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	if err := store.Put(ctx, "k", []byte("v"), time.Now()); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if err := store.Delete(ctx, "k"); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	_, _, ok, err := store.Get(ctx, "k")
	if err != nil || ok {
		t.Fatalf("删除后应不存在: ok=%v err=%v", ok, err)
	}
	// 删除不存在的 key 视为成功。
	if err := store.Delete(ctx, "k"); err != nil {
		t.Fatalf("重复删除失败: %v", err)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	type item struct {
		Name  string   `json:"name"`
		Count int      `json:"count"`
		Tags  []string `json:"tags"`
	}
	want := item{Name: "seo", Count: 3, Tags: []string{"a", "b"}}
	at := time.Unix(1700000200, 0)
	if err := store.PutJSON(ctx, "json", want, at); err != nil {
		t.Fatalf("PutJSON 失败: %v", err)
	}
	var got item
	gotAt, ok, err := store.GetInto(ctx, "json", &got)
	if err != nil || !ok {
		t.Fatalf("GetInto 失败: ok=%v err=%v", ok, err)
	}
	if got.Name != want.Name || got.Count != want.Count || len(got.Tags) != len(want.Tags) {
		t.Fatalf("解码结果 = %+v，期望 %+v", got, want)
	}
	if !gotAt.Equal(at) {
		t.Fatalf("fetchedAt = %v，期望 %v", gotAt, at)
	}
}

func TestGetIntoOnNonJSON(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	if err := store.Put(ctx, "raw", []byte("not json"), time.Now()); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	var out map[string]any
	_, ok, err := store.GetInto(ctx, "raw", &out)
	if err == nil {
		t.Fatal("非 JSON 缓存应返回错误")
	}
	if ok {
		t.Fatal("非 JSON 缓存应返回 ok=false")
	}
}

func TestEmptyArguments(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()

	if _, _, _, err := store.Get(ctx, ""); err == nil {
		t.Fatal("Get 空 key 应报错")
	}
	if err := store.Put(ctx, "", []byte("v"), time.Now()); err == nil {
		t.Fatal("Put 空 key 应报错")
	}
	if err := store.Put(ctx, "k", nil, time.Now()); err == nil {
		t.Fatal("Put 空 payload 应报错")
	}
	if err := store.Put(ctx, "k", []byte{}, time.Now()); err == nil {
		t.Fatal("Put 空 payload 应报错")
	}
	if err := store.Delete(ctx, ""); err == nil {
		t.Fatal("Delete 空 key 应报错")
	}
	if _, _, err := store.GetInto(ctx, "k", nil); err == nil {
		t.Fatal("GetInto nil out 应报错")
	}
}
