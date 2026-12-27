package database

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestLiveRedis(t *testing.T) {
	cfg := liveConfig(t, "MYDB_TEST_REDIS", Redis)
	sess, err := OpenRedis(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open redis: %v", err)
	}
	defer sess.Close()
	ctx := context.Background()
	if err := sess.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if v := sess.Version(ctx); !strings.HasPrefix(v, "Redis ") || len(v) <= len("Redis ") {
		t.Fatalf("version = %q", v)
	}
	// The live test owns its logical database.
	if err := sess.Client().FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	defer sess.Client().FlushDB(ctx)

	// Strings, TTL editing, persistence, and preserving TTL on write.
	if err := sess.SetString(ctx, "str:one", "hello"); err != nil {
		t.Fatal(err)
	}
	v, err := sess.GetValue(ctx, "str:one", 10)
	if err != nil || v.Type != "string" || v.StringValue.Text != "hello" || v.Length != 5 || v.TTL >= 0 {
		t.Fatalf("string value = %+v, %v", v, err)
	}
	if err := sess.Expire(ctx, "str:one", 60*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := sess.SetString(ctx, "str:one", "again"); err != nil {
		t.Fatal(err)
	}
	v, _ = sess.GetValue(ctx, "str:one", 10)
	if v.StringValue.Text != "again" || v.TTL <= 0 || v.TTL > 60*time.Second {
		t.Fatalf("string after expire+set = %+v", v)
	}
	if err := sess.Persist(ctx, "str:one"); err != nil {
		t.Fatal(err)
	}
	v, _ = sess.GetValue(ctx, "str:one", 10)
	if v.TTL >= 0 {
		t.Fatalf("ttl after persist = %v", v.TTL)
	}
	if err := sess.Client().Set(ctx, "str:bin", []byte{0, 1, 2, 255}, 0).Err(); err != nil {
		t.Fatal(err)
	}
	v, _ = sess.GetValue(ctx, "str:bin", 10)
	if !v.StringValue.Binary {
		t.Fatalf("binary string = %+v", v.StringValue)
	}

	// Hash: set, update, delete.
	if err := sess.HashSet(ctx, "hash:one", "b", "2"); err != nil {
		t.Fatal(err)
	}
	_ = sess.HashSet(ctx, "hash:one", "a", "1")
	_ = sess.HashSet(ctx, "hash:one", "b", "updated")
	v, err = sess.GetValue(ctx, "hash:one", 10)
	if err != nil || v.Type != "hash" || v.Length != 2 || len(v.Hash) != 2 || v.Hash[0].Field != "a" || v.Hash[1].Value != "updated" {
		t.Fatalf("hash = %+v, %v", v, err)
	}
	n, err := sess.HashDel(ctx, "hash:one", "a")
	if err != nil || n != 1 {
		t.Fatalf("hdel = %d, %v", n, err)
	}

	// List: push, set, delete exact index even with duplicate values.
	for _, s := range []string{"x", "a", "a", "z"} {
		if err := sess.ListPush(ctx, "list:one", s); err != nil {
			t.Fatal(err)
		}
	}
	if err := sess.ListSet(ctx, "list:one", 3, "Z"); err != nil {
		t.Fatal(err)
	}
	if err := sess.ListDelAt(ctx, "list:one", 1); err != nil {
		t.Fatal(err)
	}
	v, err = sess.GetValue(ctx, "list:one", 10)
	if err != nil || v.Type != "list" || strings.Join(v.List, ",") != "x,a,Z" || v.Length != 3 {
		t.Fatalf("list = %+v, %v", v, err)
	}
	// Truncation metadata.
	v, _ = sess.GetValue(ctx, "list:one", 2)
	if !v.Truncated || v.Length != 3 || len(v.List) != 2 {
		t.Fatalf("truncated list = %+v", v)
	}

	// Set: add, dedupe, remove.
	if err := sess.SetAdd(ctx, "set:one", "m1", "m2", "m1"); err != nil {
		t.Fatal(err)
	}
	v, _ = sess.GetValue(ctx, "set:one", 10)
	if v.Type != "set" || v.Length != 2 || strings.Join(v.Set, ",") != "m1,m2" {
		t.Fatalf("set = %+v", v)
	}
	if n, err := sess.SetRem(ctx, "set:one", "m1"); err != nil || n != 1 {
		t.Fatalf("srem = %d, %v", n, err)
	}

	// Sorted set: add, update score, remove.
	_ = sess.ZAdd(ctx, "zset:one", 1.5, "m1")
	_ = sess.ZAdd(ctx, "zset:one", 2.5, "m2")
	_ = sess.ZAdd(ctx, "zset:one", 0.5, "m1")
	v, _ = sess.GetValue(ctx, "zset:one", 10)
	if v.Type != "zset" || v.Length != 2 || len(v.ZSet) != 2 || v.ZSet[0].Member != "m1" || v.ZSet[0].Score != 0.5 || v.ZSet[1].Member != "m2" {
		t.Fatalf("zset = %+v", v)
	}
	if n, err := sess.ZRem(ctx, "zset:one", "m2"); err != nil || n != 1 {
		t.Fatalf("zrem = %d, %v", n, err)
	}

	// Stream: entries with fields sorted by name.
	for i := 0; i < 2; i++ {
		if err := sess.Client().XAdd(ctx, &redis.XAddArgs{Stream: "stream:one", Values: map[string]any{"name": "Ada", "n": i}}).Err(); err != nil {
			t.Fatal(err)
		}
	}
	v, err = sess.GetValue(ctx, "stream:one", 10)
	if err != nil || v.Type != "stream" || v.Length != 2 || len(v.Stream) != 2 || len(v.Stream[0].Fields) != 2 || v.Stream[0].Fields[0].Field != "n" || v.Stream[0].Fields[1].Value != "Ada" {
		t.Fatalf("stream = %+v, %v", v, err)
	}

	// Key scan with pattern, type and TTL metadata.
	keys, _, more, err := sess.ScanKeys(ctx, "str:*", 0, 50)
	if err != nil || more || len(keys) != 2 {
		t.Fatalf("scan str:* = %+v more=%v err=%v", keys, more, err)
	}
	for _, k := range keys {
		if k.Type != "string" {
			t.Fatalf("key type = %+v", k)
		}
	}
	// Scan everything, then in small pages; the union covers all keys.
	all, _, _, err := sess.ScanKeys(ctx, "*", 0, 1000)
	if err != nil || len(all) != 7 {
		t.Fatalf("scan all = %d, %v", len(all), err)
	}
	first, next, more, err := sess.ScanKeys(ctx, "*", 0, 1)
	if err != nil || len(first) == 0 {
		t.Fatalf("first page keys=%d next=%d more=%v err=%v", len(first), next, more, err)
	}
	// A small database can fit in one SCAN batch even when maxKeys is 1:
	// then there is nothing more to load and the cursor is 0.
	if next == 0 && more {
		t.Fatalf("cursor 0 must mean no more keys: %+v", first)
	}
	if next != 0 && !more {
		t.Fatalf("cursor %d must report more keys", next)
	}

	// Rename moves the value and TTL, refuses to overwrite an existing key.
	_ = sess.Expire(ctx, "hash:one", 120*time.Second)
	n, err = sess.Rename(ctx, "str:one", "str:renamed")
	if err != nil || n != 1 {
		t.Fatalf("rename = %d, %v", n, err)
	}
	v, err = sess.GetValue(ctx, "str:renamed", 10)
	if err != nil || v.StringValue.Text != "again" {
		t.Fatalf("renamed value = %+v, %v", v, err)
	}
	if _, err := sess.GetValue(ctx, "str:one", 10); err == nil {
		t.Fatal("old key still exists after rename")
	}
	if n, err := sess.Rename(ctx, "str:renamed", "hash:one"); err != nil || n != 0 {
		t.Fatalf("rename onto existing = %d, %v", n, err)
	}
	if v, err := sess.GetValue(ctx, "hash:one", 10); err != nil || v.Type != "hash" {
		t.Fatalf("existing destination changed: %+v, %v", v, err)
	}
	if n, err := sess.Rename(ctx, "hash:one", "hash:two"); err != nil || n != 1 {
		t.Fatalf("hash rename = %d, %v", n, err)
	}
	v, err = sess.GetValue(ctx, "hash:two", 10)
	if err != nil || v.Type != "hash" || v.TTL <= 0 || v.TTL > 120*time.Second {
		t.Fatalf("renamed hash = %+v, %v", v, err)
	}
	if n, err := sess.Rename(ctx, "absent", "other"); err == nil || n != 0 {
		t.Fatalf("rename missing = %d, %v (want no such key error)", n, err)
	}
	// Rename everything back to the names used by the deletion checks below.
	if n, err := sess.Rename(ctx, "str:renamed", "str:one"); err != nil || n != 1 {
		t.Fatalf("rename back = %d, %v", n, err)
	}
	if n, err := sess.Rename(ctx, "hash:two", "hash:one"); err != nil || n != 1 {
		t.Fatalf("rename hash back = %d, %v", n, err)
	}

	// Delete and missing-key errors.
	n, err = sess.Del(ctx, "str:one", "str:bin")
	if err != nil || n != 2 {
		t.Fatalf("del = %d, %v", n, err)
	}
	if _, err := sess.GetValue(ctx, "str:one", 10); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing key err = %v", err)
	}
	if _, err := sess.GetValue(ctx, "missing", 10); err == nil {
		t.Fatal("expected missing key error")
	}

	// Configuration errors.
	bad := cfg
	bad.Database = "not-a-number"
	if _, err := OpenRedis(ctx, bad); err == nil {
		t.Fatal("invalid database index should fail")
	}
	bad = cfg
	bad.Port = 1
	if _, err := OpenRedis(ctx, bad); err == nil || !strings.Contains(err.Error(), "is Redis running") {
		t.Fatalf("unreachable server err = %v", err)
	}
}

func TestParseStreamFields(t *testing.T) {
	fields, err := ParseStreamFields("event=login\nuser = ada\n\n# comment\nempty=\na=b=c\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 4 || fields[0].Field != "event" || fields[0].Value != "login" || fields[1].Field != "user" || fields[1].Value != " ada" || fields[2].Value != "" || fields[3].Value != "b=c" {
		t.Fatalf("fields = %+v", fields)
	}
	for _, bad := range []string{"", "   \n# only comment\n", "noequals", "=value\n"} {
		if _, err := ParseStreamFields(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}
