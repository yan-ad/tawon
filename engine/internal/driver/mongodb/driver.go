package mongodb

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for MongoDB using mongo-driver/v2.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineMongoDB }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	uri := cfg.URI
	if uri == "" {
		host := cfg.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := cfg.Port
		if port == 0 {
			port = 27017
		}
		u := &url.URL{
			Scheme: "mongodb",
			Host:   net.JoinHostPort(host, fmt.Sprintf("%d", port)),
		}
		if cfg.Username != "" {
			u.User = url.UserPassword(cfg.Username, cfg.Password)
		}
		if cfg.Database != "" {
			u.Path = "/" + cfg.Database
		}
		uri = u.String()
	}

	opts := options.Client().ApplyURI(uri).SetConnectTimeout(8 * time.Second)
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, fmt.Errorf("connect mongodb: %w", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("ping mongodb: %w", err)
	}
	defaultDB := cfg.Database
	if defaultDB == "" {
		defaultDB = "admin"
	}
	return &session{client: client, defaultDB: defaultDB}, nil
}

type session struct {
	client    *mongo.Client
	defaultDB string
}

func (s *session) Ping(ctx context.Context) (string, error) {
	var res struct {
		Version string `bson:"version"`
	}
	if err := s.client.Database("admin").RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&res); err != nil {
		if pingErr := s.client.Ping(ctx, nil); pingErr != nil {
			return "", pingErr
		}
		return "MongoDB", nil
	}
	return "MongoDB " + res.Version, nil
}

func (s *session) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.client.Disconnect(ctx)
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	res, err := s.client.ListDatabases(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	out := make([]types.DatabaseInfo, 0, len(res.Databases))
	for _, db := range res.Databases {
		sz := db.SizeOnDisk
		out = append(out, types.DatabaseInfo{
			Name:      db.Name,
			SizeBytes: &sz,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *session) ListSchemas(_ context.Context, _ string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, database, _ string) ([]types.TableInfo, error) {
	if database == "" {
		database = s.defaultDB
	}
	names, err := s.client.Database(database).ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := make([]types.TableInfo, 0, len(names))
	for _, n := range names {
		out = append(out, types.TableInfo{
			Name:      n,
			TableType: "COLLECTION",
		})
	}
	return out, nil
}

func (s *session) GetTableStructure(ctx context.Context, database, _, collection string) (*types.TableStructure, error) {
	if database == "" {
		database = s.defaultDB
	}
	coll := s.client.Database(database).Collection(collection)
	cur, err := coll.Find(ctx, bson.D{}, options.Find().SetLimit(25))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	fieldTypes := make(map[string]string)
	for cur.Next(ctx) {
		var doc bson.M
		if err := cur.Decode(&doc); err != nil {
			continue
		}
		for k, v := range doc {
			if _, exists := fieldTypes[k]; !exists {
				fieldTypes[k] = fmt.Sprintf("%T", v)
			}
		}
	}

	keys := make([]string, 0, len(fieldTypes))
	for k := range fieldTypes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	cols := make([]types.ColumnInfo, 0, len(keys))
	for i, k := range keys {
		cols = append(cols, types.ColumnInfo{
			Name:            k,
			DataType:        fieldTypes[k],
			Nullable:        k != "_id",
			PrimaryKey:      k == "_id",
			OrdinalPosition: i + 1,
		})
	}
	return &types.TableStructure{
		Database:    database,
		Table:       collection,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

type mongoQuerySpec struct {
	Collection string         `json:"collection"`
	Action     string         `json:"action"` // "find" | "count"
	Filter     map[string]any `json:"filter"`
	Limit      int64          `json:"limit"`
	Skip       int64          `json:"skip"`
}

func (s *session) Query(ctx context.Context, database, _, queryText string, limit int) (*types.QueryResult, error) {
	if database == "" {
		database = s.defaultDB
	}
	var spec mongoQuerySpec
	if err := json.Unmarshal([]byte(strings.TrimSpace(queryText)), &spec); err != nil {
		return nil, fmt.Errorf("mongodb query expects JSON like {\"collection\":\"users\",\"action\":\"find\",\"filter\":{}}: %w", err)
	}
	if spec.Collection == "" {
		return nil, fmt.Errorf("mongodb query requires a collection name")
	}
	if spec.Filter == nil {
		spec.Filter = map[string]any{}
	}
	coll := s.client.Database(database).Collection(spec.Collection)

	if strings.EqualFold(spec.Action, "count") {
		n, err := coll.CountDocuments(ctx, spec.Filter)
		if err != nil {
			return nil, err
		}
		return &types.QueryResult{
			Columns:  []types.ColumnMeta{{Name: "count", DataType: "int64"}},
			Rows:     [][]types.CellValue{{driver.ToCellValue(n, "int64")}},
			RowCount: 1,
		}, nil
	}

	lim := spec.Limit
	if lim <= 0 {
		lim = int64(limit)
	}
	if lim <= 0 {
		lim = 200
	}
	findOpts := options.Find().SetLimit(lim).SetSkip(spec.Skip)
	cur, err := coll.Find(ctx, spec.Filter, findOpts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	var docs []bson.M
	colSet := make(map[string]struct{})
	for cur.Next(ctx) {
		var doc bson.M
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		for k := range doc {
			colSet[k] = struct{}{}
		}
		docs = append(docs, doc)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}

	colNames := make([]string, 0, len(colSet))
	for k := range colSet {
		colNames = append(colNames, k)
	}
	sort.Slice(colNames, func(i, j int) bool {
		if colNames[i] == "_id" {
			return true
		}
		if colNames[j] == "_id" {
			return false
		}
		return colNames[i] < colNames[j]
	})

	cols := make([]types.ColumnMeta, len(colNames))
	for i, name := range colNames {
		cols[i] = types.ColumnMeta{
			Name:       name,
			DataType:   "bson",
			Nullable:   name != "_id",
			PrimaryKey: name == "_id",
		}
	}

	rows := make([][]types.CellValue, 0, len(docs))
	for _, doc := range docs {
		row := make([]types.CellValue, len(colNames))
		for i, name := range colNames {
			val, ok := doc[name]
			if !ok {
				row[i] = types.NullCell()
			} else {
				row[i] = driver.ToCellValue(val, "bson")
			}
		}
		rows = append(rows, row)
	}

	return &types.QueryResult{
		Columns:  cols,
		Rows:     rows,
		RowCount: len(rows),
	}, nil
}

func (s *session) ExecBatch(_ context.Context, _, _ string, _ []string) (int64, error) {
	return 0, fmt.Errorf("batch SQL mutations are not supported for MongoDB")
}

// MARK: - MongoSession (Document Browser & CRUD)

func (s *session) FindDocuments(ctx context.Context, database, collection, filterJSON, sortJSON string, limit, skip int64) ([]types.MongoDocument, error) {
	if database == "" {
		database = s.defaultDB
	}
	if strings.TrimSpace(collection) == "" {
		return nil, fmt.Errorf("collection name is required")
	}

	var filterDoc bson.D
	filterTrim := strings.TrimSpace(filterJSON)
	if filterTrim == "" {
		filterTrim = "{}"
	}
	if err := bson.UnmarshalExtJSON([]byte(filterTrim), false, &filterDoc); err != nil {
		return nil, fmt.Errorf("invalid filter JSON: %w", err)
	}

	if limit <= 0 {
		limit = 50
	}
	findOpts := options.Find().SetLimit(limit).SetSkip(skip)
	if sortTrim := strings.TrimSpace(sortJSON); sortTrim != "" && sortTrim != "{}" {
		var sortDoc bson.D
		if err := bson.UnmarshalExtJSON([]byte(sortTrim), false, &sortDoc); err != nil {
			return nil, fmt.Errorf("invalid sort JSON: %w", err)
		}
		findOpts.SetSort(sortDoc)
	}

	cur, err := s.client.Database(database).Collection(collection).Find(ctx, filterDoc, findOpts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	out := make([]types.MongoDocument, 0)
	for cur.Next(ctx) {
		var raw bson.D
		if err := cur.Decode(&raw); err != nil {
			return nil, err
		}
		idStr := extractMongoID(raw)
		extBytes, err := bson.MarshalExtJSONIndent(raw, false, false, "", "  ")
		if err != nil {
			return nil, err
		}
		out = append(out, types.MongoDocument{
			ID:   idStr,
			JSON: string(extBytes),
		})
	}
	return out, cur.Err()
}

func (s *session) InsertDocument(ctx context.Context, database, collection, docJSON string) (string, error) {
	if database == "" {
		database = s.defaultDB
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(strings.TrimSpace(docJSON)), false, &doc); err != nil {
		return "", fmt.Errorf("invalid document JSON: %w", err)
	}
	res, err := s.client.Database(database).Collection(collection).InsertOne(ctx, doc)
	if err != nil {
		return "", err
	}
	return formatMongoIDValue(res.InsertedID), nil
}

func (s *session) UpdateDocument(ctx context.Context, database, collection, id, docJSON string) error {
	if database == "" {
		database = s.defaultDB
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(strings.TrimSpace(docJSON)), false, &doc); err != nil {
		return fmt.Errorf("invalid document JSON: %w", err)
	}
	// Strip _id from replacement payload so MongoDB does not reject immutable _id updates.
	cleaned := make(bson.D, 0, len(doc))
	for _, elem := range doc {
		if elem.Key == "_id" {
			continue
		}
		cleaned = append(cleaned, elem)
	}
	filter := buildMongoIDFilter(id)
	_, err := s.client.Database(database).Collection(collection).ReplaceOne(ctx, filter, cleaned)
	return err
}

func (s *session) DeleteDocument(ctx context.Context, database, collection, id string) error {
	if database == "" {
		database = s.defaultDB
	}
	filter := buildMongoIDFilter(id)
	_, err := s.client.Database(database).Collection(collection).DeleteOne(ctx, filter)
	return err
}

func (s *session) AggregateDocuments(ctx context.Context, database, collection, pipelineJSON string, limit int64) ([]types.MongoDocument, error) {
	if database == "" {
		database = s.defaultDB
	}
	trimmed := strings.TrimSpace(pipelineJSON)
	if trimmed == "" {
		trimmed = "[]"
	}
	var rawStages []json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &rawStages); err != nil {
		return nil, fmt.Errorf("aggregation pipeline must be a JSON array of stages: %w", err)
	}
	pipeline := make([]bson.D, 0, len(rawStages)+1)
	for i, rawStage := range rawStages {
		var stage bson.D
		if err := bson.UnmarshalExtJSON(rawStage, false, &stage); err != nil {
			return nil, fmt.Errorf("parse pipeline stage %d: %w", i+1, err)
		}
		pipeline = append(pipeline, stage)
	}
	if limit > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$limit", Value: limit}})
	}

	cur, err := s.client.Database(database).Collection(collection).Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	out := make([]types.MongoDocument, 0)
	for cur.Next(ctx) {
		var doc bson.D
		if err := cur.Decode(&doc); err != nil {
			continue
		}
		extJSON, err := bson.MarshalExtJSONIndent(doc, false, false, "", "  ")
		if err != nil {
			continue
		}
		idVal := extractMongoID(doc)
		if idVal == "" {
			idVal = fmt.Sprintf("agg_%d", len(out)+1)
		}
		out = append(out, types.MongoDocument{
			ID:   idVal,
			JSON: string(extJSON),
		})
	}
	return out, cur.Err()
}

func extractMongoID(doc bson.D) string {
	for _, elem := range doc {
		if elem.Key == "_id" {
			return formatMongoIDValue(elem.Value)
		}
	}
	return ""
}

func formatMongoIDValue(v any) string {
	switch val := v.(type) {
	case bson.ObjectID:
		return val.Hex()
	case string:
		return val
	default:
		return fmt.Sprintf("%v", val)
	}
}

func buildMongoIDFilter(id string) bson.D {
	trimmed := strings.TrimSpace(id)
	if oid, err := bson.ObjectIDFromHex(trimmed); err == nil {
		return bson.D{{Key: "_id", Value: oid}}
	}
	return bson.D{{Key: "_id", Value: trimmed}}
}

// MARK: - MonitorSession

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	var status struct {
		Connections struct {
			Current   int64 `bson:"current"`
			Available int64 `bson:"available"`
		} `bson:"connections"`
		Mem struct {
			Resident int64 `bson:"resident"`
		} `bson:"mem"`
		Uptime int64 `bson:"uptime"`
	}
	if err := s.client.Database("admin").RunCommand(ctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&status); err == nil {
		metrics["Active Connections"] = fmt.Sprintf("%d", status.Connections.Current)
		metrics["Available Connections"] = fmt.Sprintf("%d", status.Connections.Available)
		metrics["Resident Memory"] = fmt.Sprintf("%d MB", status.Mem.Resident)
		metrics["Uptime"] = fmt.Sprintf("%ds", status.Uptime)
	}

	procs := make([]types.ProcessInfo, 0)
	var curOp struct {
		Inprog []struct {
			OpID         any    `bson:"opid"`
			Op           string `bson:"op"`
			NS           string `bson:"ns"`
			Client       string `bson:"client"`
			SecsRunning  int64  `bson:"secs_running"`
			Command      bson.M `bson:"command"`
		} `bson:"inprog"`
	}
	if err := s.client.Database("admin").RunCommand(ctx, bson.D{{Key: "currentOp", Value: true}}).Decode(&curOp); err == nil {
		for _, op := range curOp.Inprog {
			cmdBytes, _ := json.Marshal(op.Command)
			procs = append(procs, types.ProcessInfo{
				ID:         fmt.Sprintf("%v", op.OpID),
				Host:       op.Client,
				Database:   op.NS,
				State:      op.Op,
				DurationMs: op.SecsRunning * 1000,
				Query:      string(cmdBytes),
			})
		}
	}

	return &types.ServerMonitorSnapshot{
		Engine:        types.EngineMongoDB,
		ServerVersion: ver,
		Metrics:       metrics,
		Processes:     procs,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *session) KillProcess(ctx context.Context, processID string) error {
	return s.client.Database("admin").RunCommand(ctx, bson.D{
		{Key: "killOp", Value: 1},
		{Key: "op", Value: processID},
	}).Err()
}
