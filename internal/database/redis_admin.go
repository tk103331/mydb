package database

import (
	"context"
	"sort"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisKeyMemory is one key in the memory analysis report.
type RedisKeyMemory struct {
	Key  string        `json:"key"`
	Type string        `json:"type"`
	Size int64         `json:"size"`
	TTL  time.Duration `json:"ttl"`
}

// RedisSlowEntry is one Redis SLOWLOG record.
type RedisSlowEntry struct {
	ID         int64         `json:"id"`
	Time       time.Time     `json:"time"`
	Duration   time.Duration `json:"duration"`
	Command    string        `json:"command"`
	ClientAddr string        `json:"clientAddr,omitempty"`
	ClientName string        `json:"clientName,omitempty"`
}

// MemoryUsage returns the estimated memory usage of key in bytes.
func (s *RedisSession) MemoryUsage(ctx context.Context, key string) (int64, error) {
	return s.client.MemoryUsage(ctx, key).Result()
}

// DeleteKeysByPattern scans pattern and deletes matching keys in batches.
func (s *RedisSession) DeleteKeysByPattern(ctx context.Context, pattern string, progress func(scanned, deleted int64)) (int64, error) {
	if pattern == "" {
		pattern = "*"
	}
	var cursor uint64
	var scanned, deleted int64
	for {
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
		keys, next, err := s.client.Scan(ctx, cursor, pattern, 500).Result()
		if err != nil {
			return deleted, err
		}
		scanned += int64(len(keys))
		for start := 0; start < len(keys); start += 100 {
			end := start + 100
			if end > len(keys) {
				end = len(keys)
			}
			n, err := s.client.Del(ctx, keys[start:end]...).Result()
			if err != nil {
				return deleted, err
			}
			deleted += n
		}
		if progress != nil {
			progress(scanned, deleted)
		}
		cursor = next
		if cursor == 0 {
			return deleted, nil
		}
	}
}

// AnalyzeMemory samples keys matching pattern (up to limit) and returns the
// largest keys first.
func (s *RedisSession) AnalyzeMemory(ctx context.Context, pattern string, limit int) ([]RedisKeyMemory, error) {
	if pattern == "" {
		pattern = "*"
	}
	if limit <= 0 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	var keys []RedisKey
	var cursor uint64
	for len(keys) < limit {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch, next, more, err := s.ScanKeys(ctx, pattern, cursor, min(500, limit-len(keys)))
		if err != nil {
			return nil, err
		}
		keys = append(keys, batch...)
		cursor = next
		if !more || cursor == 0 {
			break
		}
	}
	out := make([]RedisKeyMemory, 0, len(keys))
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		size, err := s.client.MemoryUsage(ctx, k.Key).Result()
		if err != nil {
			// A key may have expired or MEMORY USAGE may be disabled.
			if err == redis.Nil {
				continue
			}
			size = 0
		}
		out = append(out, RedisKeyMemory{Key: k.Key, Type: k.Type, Size: size, TTL: k.TTL})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Size == out[j].Size {
			return out[i].Key < out[j].Key
		}
		return out[i].Size > out[j].Size
	})
	return out, nil
}

// SlowLogs reads up to count slow query entries.
func (s *RedisSession) SlowLogs(ctx context.Context, count int64) ([]RedisSlowEntry, error) {
	if count <= 0 {
		count = 50
	}
	if count > 500 {
		count = 500
	}
	logs, err := s.client.SlowLogGet(ctx, count).Result()
	if err != nil {
		return nil, err
	}
	out := make([]RedisSlowEntry, 0, len(logs))
	for _, l := range logs {
		out = append(out, RedisSlowEntry{
			ID: l.ID, Time: l.Time, Duration: l.Duration,
			Command: QuoteRedisCommand(l.Args), ClientAddr: l.ClientAddr, ClientName: l.ClientName,
		})
	}
	return out, nil
}
