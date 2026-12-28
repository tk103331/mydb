package database

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisSession is a live connection to a Redis server.
type RedisSession struct {
	cfg    Config
	client *redis.Client
}

// OpenRedis connects to a Redis server and verifies the connection with a
// ping. Config.Database is the logical database number (empty means 0).
func OpenRedis(ctx context.Context, cfg Config) (*RedisSession, error) {
	if !IsRedisKind(ParseKind(string(cfg.Kind))) {
		cfg.Kind = Redis
	}
	cfg = cfg.normalized()
	db := 0
	if s := strings.TrimSpace(cfg.Database); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid %s database index %q", cfg.Kind.Label(), cfg.Database)
		}
		db = n
	}
	opts := &redis.Options{
		Addr:         net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port)),
		Username:     cfg.User,
		Password:     cfg.Password,
		DB:           db,
		DialTimeout:  10 * time.Second,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	switch cfg.SSLMode {
	case "require", "verify-ca", "verify-full":
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	case "skip-verify":
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}
	}
	client := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, connectionError(cfg, err)
	}
	return &RedisSession{cfg: cfg, client: client}, nil
}

// Config returns the normalized configuration of the session.
func (s *RedisSession) Config() Config { return s.cfg }

// Client exposes the underlying go-redis client for advanced callers and
// tests.
func (s *RedisSession) Client() *redis.Client { return s.client }

// Close closes the client and its connections.
func (s *RedisSession) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	return s.client.Close()
}

// Ping verifies that the server still answers.
func (s *RedisSession) Ping(ctx context.Context) error {
	if s == nil || s.client == nil {
		return fmt.Errorf("not connected")
	}
	return s.client.Ping(ctx).Err()
}

// Version asks the server for its version string.
func (s *RedisSession) Version(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := s.client.Info(ctx, "server").Result()
	label := "Redis"
	if IsRedisKind(s.cfg.Kind) {
		label = s.cfg.Kind.Label()
	}
	if err != nil {
		return label
	}
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "redis_version:") {
			return label + " " + strings.TrimPrefix(line, "redis_version:")
		}
		if strings.HasPrefix(line, "valkey_version:") {
			return label + " " + strings.TrimPrefix(line, "valkey_version:")
		}
	}
	return label
}

// RedisKey is one entry of the key browser.
type RedisKey struct {
	Key  string
	Type string        // string, hash, list, set, zset, stream, ...
	TTL  time.Duration // negative means no expiry (-1s) or unknown/missing
}

// HasTTL reports whether the key expires.
func (k RedisKey) HasTTL() bool { return k.TTL >= 0 }

// RedisField is a hash field/value or a stream entry field.
type RedisField struct {
	Field string
	Value string
}

// RedisZItem is a sorted-set member with its score.
type RedisZItem struct {
	Member string
	Score  float64
}

// RedisStreamEntry is one entry of a stream.
type RedisStreamEntry struct {
	ID     string
	Fields []RedisField
}

// RedisValue is the loaded value of a key, capped at the requested item
// count for collections.
type RedisValue struct {
	Key         string
	Type        string
	TTL         time.Duration // negative: no expiry
	Length      int64         // total number of bytes/items on the server
	Truncated   bool          // collection had more items than loaded
	StringValue Value
	Hash        []RedisField
	List        []string
	Set         []string
	ZSet        []RedisZItem
	Stream      []RedisStreamEntry
}

// ScanKeys scans keys matching pattern starting at cursor, collecting at
// most maxKeys keys with their types and TTLs. It returns the cursor to
// continue from and whether more keys remain.
func (s *RedisSession) ScanKeys(ctx context.Context, pattern string, cursor uint64, maxKeys int) (keys []RedisKey, next uint64, more bool, err error) {
	if pattern == "" {
		pattern = "*"
	}
	if maxKeys <= 0 {
		maxKeys = 500
	}
	ordinal, next := 0, cursor
	seen := map[string]bool{}
	var raw []string
	for len(raw) < maxKeys {
		count := int64(maxKeys - len(raw))
		if count < 200 {
			count = 200
		}
		batch, c, e := s.client.Scan(ctx, next, pattern, count).Result()
		if e != nil {
			return nil, cursor, false, e
		}
		for _, k := range batch {
			if !seen[k] {
				seen[k] = true
				raw = append(raw, k)
			}
		}
		next = c
		if next == 0 {
			break
		}
		if len(raw) >= maxKeys {
			break
		}
		ordinal++
		if ordinal > 100000 { // safety stop for pathological servers
			break
		}
	}
	more = next != 0
	if len(raw) == 0 {
		return nil, next, more, nil
	}
	// Resolve type and TTL for the whole batch in one round trip.
	pipe := s.client.Pipeline()
	typeCmds := make([]*redis.StatusCmd, len(raw))
	ttlCmds := make([]*redis.DurationCmd, len(raw))
	for i, k := range raw {
		typeCmds[i] = pipe.Type(ctx, k)
		ttlCmds[i] = pipe.TTL(ctx, k)
	}
	_, _ = pipe.Exec(ctx)
	out := make([]RedisKey, 0, len(raw))
	for i, k := range raw {
		typ := typeCmds[i].Val()
		if typ == "" || typ == "none" {
			continue // expired or deleted between SCAN and TYPE
		}
		out = append(out, RedisKey{Key: k, Type: typ, TTL: ttlCmds[i].Val()})
	}
	return out, next, more, nil
}

// GetValue loads the value of key. Collections return at most maxItems
// entries and set Truncated when the server holds more.
func (s *RedisSession) GetValue(ctx context.Context, key string, maxItems int) (*RedisValue, error) {
	if maxItems <= 0 {
		maxItems = 1000
	}
	typ, err := s.client.Type(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	if typ == "none" {
		return nil, fmt.Errorf("key %q does not exist", key)
	}
	v := &RedisValue{Key: key, Type: typ}
	if ttl, err := s.client.TTL(ctx, key).Result(); err == nil {
		v.TTL = ttl
	} else {
		v.TTL = -1
	}
	switch typ {
	case "string":
		b, err := s.client.Get(ctx, key).Bytes()
		if err != nil {
			return nil, err
		}
		v.StringValue = makeValue(b)
		v.Length = int64(len(b))
	case "hash":
		n, _ := s.client.HLen(ctx, key).Result()
		v.Length = n
		seen := map[string]bool{}
		var cur uint64
		fields := []RedisField{}
		for len(fields) < maxItems {
			pairs, c, err := s.client.HScan(ctx, key, cur, "", 500).Result()
			if err != nil {
				return nil, err
			}
			for i := 0; i+1 < len(pairs); i += 2 {
				if !seen[pairs[i]] {
					seen[pairs[i]] = true
					fields = append(fields, RedisField{Field: pairs[i], Value: pairs[i+1]})
					if len(fields) >= maxItems {
						break
					}
				}
			}
			cur = c
			if cur == 0 {
				break
			}
		}
		sort.Slice(fields, func(i, j int) bool { return fields[i].Field < fields[j].Field })
		v.Hash = fields
		v.Truncated = v.Length > int64(len(fields))
	case "list":
		n, _ := s.client.LLen(ctx, key).Result()
		v.Length = n
		items, err := s.client.LRange(ctx, key, 0, int64(maxItems-1)).Result()
		if err != nil {
			return nil, err
		}
		v.List = items
		v.Truncated = n > int64(len(items))
	case "set":
		n, _ := s.client.SCard(ctx, key).Result()
		v.Length = n
		seen := map[string]bool{}
		var cur uint64
		members := []string{}
		for len(members) < maxItems {
			batch, c, err := s.client.SScan(ctx, key, cur, "", 500).Result()
			if err != nil {
				return nil, err
			}
			for _, m := range batch {
				if !seen[m] {
					seen[m] = true
					members = append(members, m)
					if len(members) >= maxItems {
						break
					}
				}
			}
			cur = c
			if cur == 0 {
				break
			}
		}
		sort.Strings(members)
		v.Set = members
		v.Truncated = n > int64(len(members))
	case "zset":
		n, _ := s.client.ZCard(ctx, key).Result()
		v.Length = n
		zs, err := s.client.ZRangeWithScores(ctx, key, 0, int64(maxItems-1)).Result()
		if err != nil {
			return nil, err
		}
		for _, z := range zs {
			v.ZSet = append(v.ZSet, RedisZItem{Member: fmt.Sprint(z.Member), Score: z.Score})
		}
		v.Truncated = n > int64(len(v.ZSet))
	case "stream":
		n, _ := s.client.XLen(ctx, key).Result()
		v.Length = n
		msgs, err := s.client.XRangeN(ctx, key, "-", "+", int64(maxItems)).Result()
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			names := make([]string, 0, len(m.Values))
			for name := range m.Values {
				names = append(names, name)
			}
			sort.Strings(names)
			entry := RedisStreamEntry{ID: m.ID}
			for _, name := range names {
				entry.Fields = append(entry.Fields, RedisField{Field: name, Value: redisDisplay(m.Values[name])})
			}
			v.Stream = append(v.Stream, entry)
		}
		v.Truncated = n > int64(len(v.Stream))
	}
	return v, nil
}

func redisDisplay(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return makeValue(v).Text
}

// SetString sets a string key's value without changing its TTL.
func (s *RedisSession) SetString(ctx context.Context, key, value string) error {
	return s.client.SetArgs(ctx, key, value, redis.SetArgs{KeepTTL: true}).Err()
}

// HashSet sets a hash field.
func (s *RedisSession) HashSet(ctx context.Context, key, field, value string) error {
	return s.client.HSet(ctx, key, field, value).Err()
}

// HashDel removes hash fields.
func (s *RedisSession) HashDel(ctx context.Context, key string, fields ...string) (int64, error) {
	if len(fields) == 0 {
		return 0, nil
	}
	return s.client.HDel(ctx, key, fields...).Result()
}

// ListSet replaces the value at a list index.
func (s *RedisSession) ListSet(ctx context.Context, key string, index int64, value string) error {
	return s.client.LSet(ctx, key, index, value).Err()
}

// ListPush appends a value to the right end of a list.
func (s *RedisSession) ListPush(ctx context.Context, key, value string) error {
	return s.client.RPush(ctx, key, value).Err()
}

// ListDelAt removes the element at index: it marks the element with a unique
// token in the same transaction that removes the token, so equal values
// elsewhere in the list are left alone.
func (s *RedisSession) ListDelAt(ctx context.Context, key string, index int64) error {
	marker := fmt.Sprintf("\x00mydb-deleted-%d-%d", time.Now().UnixNano(), index)
	pipe := s.client.TxPipeline()
	pipe.LSet(ctx, key, index, marker)
	pipe.LRem(ctx, key, 1, marker)
	_, err := pipe.Exec(ctx)
	return err
}

// SetAdd adds members to a set.
func (s *RedisSession) SetAdd(ctx context.Context, key string, members ...string) error {
	if len(members) == 0 {
		return nil
	}
	args := make([]any, len(members))
	for i, m := range members {
		args[i] = m
	}
	return s.client.SAdd(ctx, key, args...).Err()
}

// SetRem removes members from a set.
func (s *RedisSession) SetRem(ctx context.Context, key string, members ...string) (int64, error) {
	if len(members) == 0 {
		return 0, nil
	}
	args := make([]any, len(members))
	for i, m := range members {
		args[i] = m
	}
	return s.client.SRem(ctx, key, args...).Result()
}

// ZAdd adds or updates a sorted-set member with its score.
func (s *RedisSession) ZAdd(ctx context.Context, key string, score float64, member string) error {
	return s.client.ZAdd(ctx, key, redis.Z{Score: score, Member: member}).Err()
}

// ZRem removes members from a sorted set.
func (s *RedisSession) ZRem(ctx context.Context, key string, members ...string) (int64, error) {
	if len(members) == 0 {
		return 0, nil
	}
	args := make([]any, len(members))
	for i, m := range members {
		args[i] = m
	}
	return s.client.ZRem(ctx, key, args...).Result()
}

// Del deletes keys.
// Rename moves key to newKey without overwriting an existing destination. It
// returns 1 when the key was renamed and 0 when newKey already exists. The
// value and its TTL move with the key; newKey == key is a no-op.
func (s *RedisSession) Rename(ctx context.Context, key, newKey string) (int64, error) {
	if newKey == key {
		return 1, nil
	}
	ok, err := s.client.RenameNX(ctx, key, newKey).Result()
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	return 1, nil
}

// ParseStreamFields parses stream entry fields written as one "field=value"
// per line. Blank lines and lines starting with # are ignored; values may be
// empty and may contain '=' after the first one.
func ParseStreamFields(text string) ([]RedisField, error) {
	var out []RedisField
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		field, value, ok := strings.Cut(line, "=")
		field = strings.TrimSpace(field)
		if !ok || field == "" {
			return nil, fmt.Errorf("line %d: expected field=value", i+1)
		}
		out = append(out, RedisField{Field: field, Value: value})
	}
	if len(out) == 0 {
		return nil, errors.New("enter at least one field=value pair")
	}
	return out, nil
}

// StreamAdd appends an entry to a stream key and returns its generated ID.
func (s *RedisSession) StreamAdd(ctx context.Context, key string, fields []RedisField) (string, error) {
	if len(fields) == 0 {
		return "", errors.New("a stream entry needs at least one field")
	}
	values := make([]any, 0, len(fields)*2)
	for _, f := range fields {
		values = append(values, f.Field, f.Value)
	}
	return s.client.XAdd(ctx, &redis.XAddArgs{Stream: key, Values: values}).Result()
}

// StreamDel removes entries by ID from a stream key and returns how many
// entries were deleted.
func (s *RedisSession) StreamDel(ctx context.Context, key string, ids ...string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	return s.client.XDel(ctx, key, ids...).Result()
}

func (s *RedisSession) Del(ctx context.Context, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	return s.client.Del(ctx, keys...).Result()
}

// Expire sets a key's TTL.
func (s *RedisSession) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return s.client.PExpire(ctx, key, ttl).Err()
}

// Persist removes a key's TTL.
func (s *RedisSession) Persist(ctx context.Context, key string) error {
	return s.client.Persist(ctx, key).Err()
}
