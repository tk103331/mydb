package database

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
)

// Dashboard gathers MongoDB deployment metrics and database sizes.
func (s *MongoSession) Dashboard(ctx context.Context) ServerDashboard {
	var d ServerDashboard
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			d.Items = append(d.Items, InfoItem{Label: label, Value: value})
		}
	}
	admin := s.client.Database("admin")
	var build struct {
		Version string `bson:"version"`
	}
	if err := admin.RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&build); err == nil {
		label := "MongoDB"
		if IsMongoKind(s.cfg.Kind) {
			label = s.cfg.Kind.Label()
		}
		add("Engine", label+" "+build.Version)
	}
	var status struct {
		Host        string  `bson:"host"`
		Version     string  `bson:"version"`
		Uptime      float64 `bson:"uptime"`
		Connections struct {
			Current      int `bson:"current"`
			Available    int `bson:"available"`
			TotalCreated int `bson:"totalCreated"`
		} `bson:"connections"`
		Opcounters struct {
			Query  float64 `bson:"query"`
			Insert float64 `bson:"insert"`
			Update float64 `bson:"update"`
			Delete float64 `bson:"delete"`
		} `bson:"opcounters"`
	}
	if err := admin.RunCommand(ctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&status); err == nil {
		if status.Host != "" {
			add("Host", status.Host)
		}
		if status.Uptime > 0 {
			add("Uptime", dashboardDuration(int64(status.Uptime)))
		}
		add("Active connections", fmt.Sprintf("%d (available %d)", status.Connections.Current, status.Connections.Available))
		add("Operations", fmt.Sprintf("query %.0f · insert %.0f · update %.0f · delete %.0f",
			status.Opcounters.Query, status.Opcounters.Insert, status.Opcounters.Update, status.Opcounters.Delete))
	}
	var list struct {
		Databases []struct {
			Name       string  `bson:"name"`
			SizeOnDisk float64 `bson:"sizeOnDisk"`
			Empty      bool    `bson:"empty"`
		} `bson:"databases"`
	}
	if err := admin.RunCommand(ctx, bson.D{{Key: "listDatabases", Value: 1}, {Key: "nameOnly", Value: false}}).Decode(&list); err == nil {
		for _, db := range list.Databases {
			d.Databases = append(d.Databases, DatabaseSize{
				Name: db.Name, SizeBytes: int64(db.SizeOnDisk), Detail: dashboardBytes(int64(db.SizeOnDisk)),
			})
		}
	}
	return d
}

// Dashboard gathers Redis server information and keyspace counts.
func (s *RedisSession) Dashboard(ctx context.Context) ServerDashboard {
	var d ServerDashboard
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			d.Items = append(d.Items, InfoItem{Label: label, Value: value})
		}
	}
	info, err := s.client.Info(ctx, "server", "clients", "memory", "stats", "keyspace").Result()
	if err != nil {
		return d
	}
	kv := map[string]string{}
	var keyspaces []string
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "db") && strings.Contains(line, ":") {
			keyspaces = append(keyspaces, line)
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			kv[k] = v
		}
	}
	label := "Redis"
	if IsRedisKind(s.cfg.Kind) {
		label = s.cfg.Kind.Label()
	}
	if v := kv["valkey_version"]; v != "" {
		add("Engine", label+" "+v)
	} else if v := kv["redis_version"]; v != "" {
		add("Engine", label+" "+v)
	}
	if v := kv["uptime_in_seconds"]; v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			add("Uptime", dashboardDuration(n))
		}
	}
	if v := kv["connected_clients"]; v != "" {
		add("Clients", v)
	}
	if v := kv["used_memory_human"]; v != "" {
		add("Used memory", v)
	}
	if v := kv["used_memory_peak_human"]; v != "" {
		add("Peak memory", v)
	}
	if v := kv["total_commands_processed"]; v != "" {
		add("Commands processed", v)
	}
	if v := kv["keyspace_hits"]; v != "" {
		if misses := kv["keyspace_misses"]; misses != "" {
			add("Cache hits/misses", v+" / "+misses)
		}
	}
	if v := kv["expired_keys"]; v != "" {
		add("Expired keys", v)
	}
	for _, line := range keyspaces {
		name, stats, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		parts := map[string]string{}
		for _, item := range strings.Split(stats, ",") {
			if k, v, ok := strings.Cut(item, "="); ok {
				parts[k] = v
			}
		}
		keys, _ := strconv.ParseInt(parts["keys"], 10, 64)
		expires, _ := strconv.ParseInt(parts["expires"], 10, 64)
		avg, _ := strconv.ParseInt(parts["avg_ttl"], 10, 64)
		detail := fmt.Sprintf("%d keys · %d expiring", keys, expires)
		if avg > 0 {
			detail += fmt.Sprintf(" · avg TTL %s", dashboardDuration(avg/1000))
		}
		d.Databases = append(d.Databases, DatabaseSize{Name: name, SizeBytes: keys, Detail: detail})
	}
	return d
}
