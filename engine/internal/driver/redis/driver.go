package redis

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for Redis / Valkey using redis/go-redis/v9.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineRedis }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port == 0 {
		port = 6379
	}
	dbIdx := 0
	if cfg.Database != "" {
		cleaned := strings.TrimPrefix(strings.ToLower(cfg.Database), "db")
		if parsed, err := strconv.Atoi(cleaned); err == nil {
			dbIdx = parsed
		}
	}

	opts := &goredis.Options{
		Addr:        net.JoinHostPort(host, fmt.Sprintf("%d", port)),
		Username:    cfg.Username,
		Password:    cfg.Password,
		DB:          dbIdx,
		DialTimeout: 8 * time.Second,
	}
	if cfg.TLS != nil && cfg.TLS.Enabled {
		opts.TLSConfig = &tls.Config{InsecureSkipVerify: cfg.TLS.SkipVerify}
	}

	client := goredis.NewClient(opts)
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return &session{client: client, defaultDB: dbIdx}, nil
}

type session struct {
	client    *goredis.Client
	defaultDB int
}

func (s *session) Ping(ctx context.Context) (string, error) {
	info, err := s.client.Info(ctx, "server").Result()
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(info, "\n") {
		if strings.HasPrefix(line, "redis_version:") {
			return "Redis " + strings.TrimSpace(strings.TrimPrefix(line, "redis_version:")), nil
		}
	}
	return "Redis", nil
}

func (s *session) Close() error { return s.client.Close() }

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	keyCounts := make(map[int]int64)
	if info, err := s.client.Info(ctx, "keyspace").Result(); err == nil {
		for _, line := range strings.Split(info, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "db") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					if idx, err := strconv.Atoi(strings.TrimPrefix(parts[0], "db")); err == nil {
						for _, kv := range strings.Split(parts[1], ",") {
							if strings.HasPrefix(kv, "keys=") {
								if c, err := strconv.ParseInt(strings.TrimPrefix(kv, "keys="), 10, 64); err == nil {
									keyCounts[idx] = c
								}
							}
						}
					}
				}
			}
		}
	}

	out := make([]types.DatabaseInfo, 0, 16)
	for i := 0; i < 16; i++ {
		comment := ""
		if cnt, ok := keyCounts[i]; ok {
			comment = fmt.Sprintf("%d keys", cnt)
		}
		out = append(out, types.DatabaseInfo{
			Name:    fmt.Sprintf("db%d", i),
			Comment: comment,
		})
	}
	return out, nil
}

func (s *session) ListSchemas(_ context.Context, _ string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, _, _ string) ([]types.TableInfo, error) {
	keys, _, err := s.client.Scan(ctx, 0, "*", 500).Result()
	if err != nil {
		return nil, err
	}
	out := make([]types.TableInfo, 0, len(keys))
	for _, k := range keys {
		out = append(out, types.TableInfo{
			Name:      k,
			TableType: "KEY",
		})
	}
	return out, nil
}

func (s *session) GetTableStructure(ctx context.Context, database, _, key string) (*types.TableStructure, error) {
	keyType, err := s.client.Type(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	ttl, _ := s.client.TTL(ctx, key).Result()
	return &types.TableStructure{
		Database: database,
		Table:    key,
		Columns: []types.ColumnInfo{
			{Name: "key", DataType: "string", PrimaryKey: true, OrdinalPosition: 1},
			{Name: "type", DataType: keyType, OrdinalPosition: 2},
			{Name: "ttl", DataType: ttl.String(), OrdinalPosition: 3},
			{Name: "value", DataType: keyType, OrdinalPosition: 4},
		},
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	args := splitCommandArgs(queryText)
	if len(args) == 0 {
		return &types.QueryResult{Columns: []types.ColumnMeta{}, Rows: [][]types.CellValue{}}, nil
	}

	// Special rich view when scanning keys: return key, type, ttl, preview.
	if strings.EqualFold(args[0], "SCAN") {
		pattern := "*"
		count := int64(200)
		for i := 1; i < len(args)-1; i++ {
			if strings.EqualFold(args[i], "MATCH") {
				pattern = args[i+1]
			}
			if strings.EqualFold(args[i], "COUNT") {
				if n, err := strconv.ParseInt(args[i+1], 10, 64); err == nil && n > 0 {
					count = n
				}
			}
		}
		if limit > 0 && int64(limit) < count {
			count = int64(limit)
		}
		keys, _, err := s.client.Scan(ctx, 0, pattern, count).Result()
		if err != nil {
			return nil, err
		}
		rows := make([][]types.CellValue, 0, len(keys))
		for _, k := range keys {
			kt, _ := s.client.Type(ctx, k).Result()
			ttl, _ := s.client.TTL(ctx, k).Result()
			valPreview := s.previewKeyValue(ctx, k, kt)
			rows = append(rows, []types.CellValue{
				driver.ToCellValue(k, "string"),
				driver.ToCellValue(kt, "string"),
				driver.ToCellValue(int64(ttl.Seconds()), "int"),
				valPreview,
			})
		}
		return &types.QueryResult{
			Columns: []types.ColumnMeta{
				{Name: "key", DataType: "string", PrimaryKey: true},
				{Name: "type", DataType: "string"},
				{Name: "ttl_sec", DataType: "int"},
				{Name: "value", DataType: "any"},
			},
			Rows:     rows,
			RowCount: len(rows),
		}, nil
	}

	rawArgs := make([]any, len(args))
	for i, a := range args {
		rawArgs[i] = a
	}
	res, err := s.client.Do(ctx, rawArgs...).Result()
	if err != nil {
		return nil, err
	}
	return formatRedisResult(res), nil
}

func (s *session) previewKeyValue(ctx context.Context, key, keyType string) types.CellValue {
	switch keyType {
	case "string":
		v, err := s.client.Get(ctx, key).Result()
		if err != nil {
			return types.NullCell()
		}
		return driver.ToCellValue(v, "string")
	case "hash":
		m, err := s.client.HGetAll(ctx, key).Result()
		if err != nil {
			return types.NullCell()
		}
		b, _ := json.Marshal(m)
		return types.CellValue{Kind: types.CellJSON, Display: string(b), Raw: string(b)}
	case "list":
		items, err := s.client.LRange(ctx, key, 0, 50).Result()
		if err != nil {
			return types.NullCell()
		}
		b, _ := json.Marshal(items)
		return types.CellValue{Kind: types.CellJSON, Display: string(b), Raw: string(b)}
	case "set":
		items, err := s.client.SMembers(ctx, key).Result()
		if err != nil {
			return types.NullCell()
		}
		b, _ := json.Marshal(items)
		return types.CellValue{Kind: types.CellJSON, Display: string(b), Raw: string(b)}
	case "zset":
		items, err := s.client.ZRangeWithScores(ctx, key, 0, 50).Result()
		if err != nil {
			return types.NullCell()
		}
		b, _ := json.Marshal(items)
		return types.CellValue{Kind: types.CellJSON, Display: string(b), Raw: string(b)}
	default:
		return driver.ToCellValue("<"+keyType+">", "string")
	}
}

func formatRedisResult(res any) *types.QueryResult {
	switch v := res.(type) {
	case []any:
		rows := make([][]types.CellValue, 0, len(v))
		for i, item := range v {
			rows = append(rows, []types.CellValue{
				driver.ToCellValue(i, "int"),
				driver.ToCellValue(item, "string"),
			})
		}
		return &types.QueryResult{
			Columns:  []types.ColumnMeta{{Name: "index", DataType: "int"}, {Name: "value", DataType: "any"}},
			Rows:     rows,
			RowCount: len(rows),
		}
	default:
		return &types.QueryResult{
			Columns:  []types.ColumnMeta{{Name: "result", DataType: "any"}},
			Rows:     [][]types.CellValue{{driver.ToCellValue(v, "string")}},
			RowCount: 1,
		}
	}
}

func (s *session) ExecBatch(ctx context.Context, _, _ string, statements []string) (int64, error) {
	var total int64
	for _, stmt := range statements {
		if _, err := s.Query(ctx, "", "", stmt, 1); err != nil {
			return total, err
		}
		total++
	}
	return total, nil
}

func (s *session) ScanKeys(ctx context.Context, pattern string, limit int) ([]types.RedisKeySummary, error) {
	if strings.TrimSpace(pattern) == "" {
		pattern = "*"
	}
	if limit <= 0 {
		limit = 200
	}
	keys, _, err := s.client.Scan(ctx, 0, pattern, int64(limit)).Result()
	if err != nil {
		return nil, err
	}
	out := make([]types.RedisKeySummary, 0, len(keys))
	for _, k := range keys {
		kt, _ := s.client.Type(ctx, k).Result()
		ttl, _ := s.client.TTL(ctx, k).Result()
		out = append(out, types.RedisKeySummary{
			Key:        k,
			KeyType:    kt,
			TTLSeconds: int64(ttl.Seconds()),
		})
	}
	return out, nil
}

func (s *session) GetKeyDetail(ctx context.Context, key string) (*types.RedisKeyDetail, error) {
	kt, err := s.client.Type(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	ttl, _ := s.client.TTL(ctx, key).Result()
	detail := &types.RedisKeyDetail{
		Key:        key,
		KeyType:    kt,
		TTLSeconds: int64(ttl.Seconds()),
	}
	switch kt {
	case "string":
		v, err := s.client.Get(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		detail.StringVal = v
	case "hash":
		m, err := s.client.HGetAll(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		detail.HashVal = m
	case "list":
		items, err := s.client.LRange(ctx, key, 0, 500).Result()
		if err != nil {
			return nil, err
		}
		detail.ListVal = items
	case "set":
		items, err := s.client.SMembers(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		detail.ListVal = items
	case "zset":
		zs, err := s.client.ZRangeWithScores(ctx, key, 0, 500).Result()
		if err != nil {
			return nil, err
		}
		items := make([]string, 0, len(zs))
		for _, z := range zs {
			items = append(items, fmt.Sprintf("%v (score: %g)", z.Member, z.Score))
		}
		detail.ListVal = items
	}
	return detail, nil
}

func (s *session) SetStringKey(ctx context.Context, key, value string, ttlSeconds int64) error {
	var exp time.Duration
	if ttlSeconds > 0 {
		exp = time.Duration(ttlSeconds) * time.Second
	}
	return s.client.Set(ctx, key, value, exp).Err()
}

func (s *session) SetKeyTTL(ctx context.Context, key string, ttlSeconds int64) error {
	if ttlSeconds <= 0 {
		return s.client.Persist(ctx, key).Err()
	}
	return s.client.Expire(ctx, key, time.Duration(ttlSeconds)*time.Second).Err()
}

func (s *session) DeleteKey(ctx context.Context, key string) error {
	return s.client.Del(ctx, key).Err()
}

func (s *session) PublishMessage(ctx context.Context, channel, payload string) (int64, error) {
	return s.client.Publish(ctx, channel, payload).Result()
}

func (s *session) ListPubSubChannels(ctx context.Context, pattern string) ([]string, error) {
	if strings.TrimSpace(pattern) == "" {
		pattern = "*"
	}
	channels, err := s.client.PubSubChannels(ctx, pattern).Result()
	if err != nil {
		return nil, err
	}
	sort.Strings(channels)
	return channels, nil
}

func (s *session) PollPubSub(ctx context.Context, channels []string, durationMs int) ([]types.RedisPubSubMessage, error) {
	if len(channels) == 0 {
		return []types.RedisPubSubMessage{}, nil
	}
	if durationMs <= 0 {
		durationMs = 1500
	}
	if durationMs > 10000 {
		durationMs = 10000
	}
	sub := s.client.Subscribe(ctx, channels...)
	defer sub.Close()

	// Wait for subscription confirmation
	if _, err := sub.ReceiveTimeout(ctx, 2*time.Second); err != nil {
		return nil, err
	}

	out := make([]types.RedisPubSubMessage, 0)
	timer := time.NewTimer(time.Duration(durationMs) * time.Millisecond)
	defer timer.Stop()

	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return out, nil
		case <-timer.C:
			return out, nil
		case msg, ok := <-ch:
			if !ok {
				return out, nil
			}
			out = append(out, types.RedisPubSubMessage{
				Channel:    msg.Channel,
				Payload:    msg.Payload,
				ReceivedAt: time.Now().UTC().Format(time.RFC3339),
			})
			if len(out) >= 100 {
				return out, nil
			}
		}
	}
}

func (s *session) RunCommand(ctx context.Context, commandLine string) (*types.RedisCommandResult, error) {
	args := splitCommandArgs(commandLine)
	if len(args) == 0 {
		return nil, fmt.Errorf("redis command is empty")
	}
	rawArgs := make([]any, len(args))
	for i, a := range args {
		rawArgs[i] = a
	}
	start := time.Now()
	res, err := s.client.Do(ctx, rawArgs...).Result()
	if err != nil {
		return nil, err
	}
	return &types.RedisCommandResult{
		Command:    strings.TrimSpace(commandLine),
		Output:     formatRedisConsoleValue(res),
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

func formatRedisConsoleValue(v any) string {
	switch val := v.(type) {
	case nil:
		return "(nil)"
	case string:
		return val
	case []byte:
		return string(val)
	case []any:
		if len(val) == 0 {
			return "(empty array)"
		}
		var sb strings.Builder
		for i, item := range val {
			fmt.Fprintf(&sb, "%d) %s\n", i+1, formatRedisConsoleValue(item))
		}
		return strings.TrimRight(sb.String(), "\n")
	case map[any]any:
		b, err := json.MarshalIndent(val, "", "  ")
		if err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", val)
	default:
		return fmt.Sprintf("%v", val)
	}
}

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	if info, err := s.client.Info(ctx, "clients", "memory", "stats").Result(); err == nil {
		wanted := map[string]string{
			"connected_clients":        "Connected Clients",
			"used_memory_human":        "Used Memory",
			"instantaneous_ops_per_sec": "Ops / sec",
			"total_commands_processed": "Total Commands",
			"keyspace_hits":            "Cache Hits",
			"keyspace_misses":          "Cache Misses",
		}
		for _, line := range strings.Split(info, "\n") {
			line = strings.TrimSpace(line)
			if k, v, ok := strings.Cut(line, ":"); ok {
				if label, exists := wanted[k]; exists {
					metrics[label] = v
				}
			}
		}
	}

	procs := make([]types.ProcessInfo, 0)
	if cl, err := s.client.ClientList(ctx).Result(); err == nil {
		for _, line := range strings.Split(cl, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			kv := make(map[string]string)
			for _, field := range strings.Fields(line) {
				if k, v, ok := strings.Cut(field, "="); ok {
					kv[k] = v
				}
			}
			ageSec, _ := strconv.ParseInt(kv["age"], 10, 64)
			procs = append(procs, types.ProcessInfo{
				ID:         kv["id"],
				User:       kv["user"],
				Host:       kv["addr"],
				Database:   "db" + kv["db"],
				State:      kv["flags"],
				DurationMs: ageSec * 1000,
				Query:      kv["cmd"],
			})
		}
	}

	return &types.ServerMonitorSnapshot{
		Engine:        types.EngineRedis,
		ServerVersion: ver,
		Metrics:       metrics,
		Processes:     procs,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *session) KillProcess(ctx context.Context, processID string) error {
	id, err := strconv.ParseInt(strings.TrimSpace(processID), 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("invalid redis client id %q", processID)
	}
	return s.client.Do(ctx, "CLIENT", "KILL", "ID", id).Err()
}

func splitCommandArgs(input string) []string {
	var args []string
	var cur strings.Builder
	inQuote := byte(0)
	for i := 0; i < len(input); i++ {
		ch := input[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}
