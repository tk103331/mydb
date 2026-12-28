package database

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/bsontype"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"
)

// MongoSession is a live connection to a MongoDB deployment.
type MongoSession struct {
	cfg    Config
	client *mongo.Client
}

// OpenMongo connects to MongoDB and verifies the connection with a ping.
// Config.Database is the default database (empty means none); Config.Params
// becomes URI query parameters such as authSource or replicaSet.
func OpenMongo(ctx context.Context, cfg Config) (*MongoSession, error) {
	if !IsMongoKind(ParseKind(string(cfg.Kind))) {
		cfg.Kind = MongoDB
	}
	cfg = cfg.normalized()
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port == 0 {
		port = 27017
	}
	u := url.URL{Scheme: "mongodb", Host: net.JoinHostPort(host, strconv.Itoa(port))}
	if cfg.User != "" {
		u.User = url.UserPassword(cfg.User, cfg.Password)
	}
	if cfg.Database != "" {
		u.Path = "/" + cfg.Database
	}
	q := url.Values{}
	switch cfg.SSLMode {
	case "require":
		q.Set("tls", "true")
	case "skip-verify":
		q.Set("tls", "true")
		q.Set("tlsAllowInvalidCertificates", "true")
	}
	for k, v := range ParseParams(cfg.Params) {
		q.Set(k, v)
	}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(u.String()).
		SetConnectTimeout(10*time.Second).
		SetServerSelectionTimeout(10*time.Second))
	if err != nil {
		return nil, connectionError(cfg, err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx, readpref.Primary()); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, connectionError(cfg, err)
	}
	return &MongoSession{cfg: cfg, client: client}, nil
}

// Config returns the normalized configuration of the session.
func (s *MongoSession) Config() Config { return s.cfg }

// Client exposes the underlying mongo client for tests and advanced callers.
func (s *MongoSession) Client() *mongo.Client { return s.client }

// Close disconnects the client.
func (s *MongoSession) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.client.Disconnect(ctx)
}

// Ping verifies that the deployment still answers.
func (s *MongoSession) Ping(ctx context.Context) error {
	if s == nil || s.client == nil {
		return errors.New("not connected")
	}
	return s.client.Ping(ctx, readpref.Primary())
}

// Version asks the server for its version string.
func (s *MongoSession) Version(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var res struct {
		Version string `bson:"version"`
	}
	if err := s.client.Database("admin").RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&res); err != nil || res.Version == "" {
		return ""
	}
	label := "MongoDB"
	if IsMongoKind(s.cfg.Kind) {
		label = s.cfg.Kind.Label()
	}
	return label + " " + res.Version
}

func (s *MongoSession) database(name string) (*mongo.Database, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = s.cfg.Database
	}
	if name == "" {
		return nil, errors.New("database name is required")
	}
	return s.client.Database(name), nil
}

// ListDatabases returns the database names, hiding the admin, config and
// local system databases when user databases exist.
func (s *MongoSession) ListDatabases(ctx context.Context) ([]string, error) {
	names, err := s.client.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	system := map[string]bool{"admin": true, "config": true, "local": true}
	var out []string
	for _, n := range names {
		if !system[n] {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		out = names
	}
	sort.Strings(out)
	return out, nil
}

// MongoCollection describes a collection or view.
type MongoCollection struct {
	Name string
	Type string // collection, view, timeseries, ...
}

// ListCollections lists the collections and views of a database.
func (s *MongoSession) ListCollections(ctx context.Context, dbName string) ([]MongoCollection, error) {
	db, err := s.database(dbName)
	if err != nil {
		return nil, err
	}
	cur, err := db.ListCollections(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []MongoCollection
	for cur.Next(ctx) {
		var doc struct {
			Name string `bson:"name"`
			Type string `bson:"type"`
		}
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		if strings.HasPrefix(doc.Name, "system.") {
			continue
		}
		typ := doc.Type
		if typ == "" {
			typ = "collection"
		}
		out = append(out, MongoCollection{Name: doc.Name, Type: typ})
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// MongoIndex describes an index on a collection.
type MongoIndex struct {
	Name   string
	Keys   string // compact JSON, e.g. {"email": 1}
	Unique bool
}

// ListIndexes lists the indexes of a collection.
func (s *MongoSession) ListIndexes(ctx context.Context, dbName, collName string) ([]MongoIndex, error) {
	db, err := s.database(dbName)
	if err != nil {
		return nil, err
	}
	cur, err := db.Collection(collName).Indexes().List(ctx)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []MongoIndex
	for cur.Next(ctx) {
		var doc struct {
			Name   string   `bson:"name"`
			Key    bson.Raw `bson:"key"`
			Unique bool     `bson:"unique"`
		}
		if err := bson.Unmarshal(cur.Current, &doc); err != nil {
			return nil, err
		}
		keys := ""
		if len(doc.Key) > 0 {
			if data, err := bson.MarshalExtJSON(doc.Key, false, false); err == nil {
				keys = string(data)
			}
		}
		out = append(out, MongoIndex{Name: doc.Name, Keys: keys, Unique: doc.Unique})
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// MongoDocument is one document of a query result.
type MongoDocument struct {
	ID   string // canonical extended JSON of the _id value
	JSON string // pretty relaxed extended JSON of the whole document
	Raw  bson.Raw
}

// MongoQueryResult is a page of documents plus a tabular view of their
// top-level fields for the grid.
type MongoQueryResult struct {
	Columns   []string
	Rows      [][]Value
	Docs      []MongoDocument
	Total     int64
	HasTotal  bool
	Truncated bool
	Elapsed   time.Duration
}

// mongoRawValueExtJSON extracts the extended JSON text of one BSON value.
func mongoRawValueExtJSON(rv bson.RawValue, canonical bool) string {
	data, err := bson.MarshalExtJSON(bson.D{{Key: "v", Value: rv}}, canonical, false)
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(data))
	const prefix = `{"v":`
	if strings.HasPrefix(s, prefix) && strings.HasSuffix(s, "}") {
		return strings.TrimSpace(s[len(prefix) : len(s)-1])
	}
	return ""
}

func mongoValueFromRaw(rv bson.RawValue) Value {
	switch rv.Type {
	case 0, bsontype.Null, bsontype.Undefined:
		return Value{Null: true, Text: "NULL"}
	case bsontype.String:
		s := rv.StringValue()
		return Value{Raw: s, Text: s}
	case bsontype.ObjectID:
		oid := rv.ObjectID()
		return Value{Raw: oid, Text: oid.Hex()}
	case bsontype.Int32:
		n := rv.Int32()
		return Value{Raw: int64(n), Text: strconv.FormatInt(int64(n), 10)}
	case bsontype.Int64:
		n := rv.Int64()
		return Value{Raw: n, Text: strconv.FormatInt(n, 10)}
	case bsontype.Double:
		f := rv.Double()
		return Value{Raw: f, Text: strconv.FormatFloat(f, 'g', -1, 64)}
	case bsontype.Boolean:
		b := rv.Boolean()
		return Value{Raw: b, Text: strconv.FormatBool(b)}
	case bsontype.DateTime:
		t := time.UnixMilli(rv.DateTime()).UTC()
		return Value{Raw: t, Text: t.Format(time.RFC3339Nano)}
	case bsontype.Decimal128:
		d := rv.Decimal128().String()
		return Value{Raw: d, Text: d}
	case bsontype.Binary:
		_, data := rv.Binary()
		return Value{Raw: data, Text: fmt.Sprintf("BIN (%d bytes)", len(data)), Binary: true}
	default:
		text := mongoRawValueExtJSON(rv, false)
		if text == "" {
			text = rv.String()
		}
		return Value{Raw: text, Text: text}
	}
}

// mongoIDJSON returns the canonical extended JSON text of an _id value.
func mongoIDJSON(rv bson.RawValue) string {
	return mongoRawValueExtJSON(rv, true)
}

// parseMongoID parses canonical extended JSON text back into an _id value.
func parseMongoID(idJSON string) (bson.RawValue, error) {
	var holder struct {
		V bson.RawValue `bson:"v"`
	}
	if err := bson.UnmarshalExtJSON([]byte(`{"v":`+strings.TrimSpace(idJSON)+`}`), true, &holder); err != nil {
		return bson.RawValue{}, fmt.Errorf("invalid document id: %w", err)
	}
	if holder.V.Type == 0 {
		return bson.RawValue{}, errors.New("invalid document id: missing value")
	}
	return holder.V, nil
}

// FindDocuments queries a collection with a relaxed Extended JSON filter,
// ordered by _id, returning one page of documents and their fields as a
// table. filterJSON empty or "{}" matches every document.
func (s *MongoSession) FindDocuments(ctx context.Context, dbName, collName, filterJSON string, skip, limit int) (*MongoQueryResult, error) {
	t0 := time.Now()
	db, err := s.database(dbName)
	if err != nil {
		return nil, err
	}
	filter := bson.D{}
	if trimmed := strings.TrimSpace(filterJSON); trimmed != "" {
		if err := bson.UnmarshalExtJSON([]byte(trimmed), false, &filter); err != nil {
			return nil, fmt.Errorf("invalid filter JSON: %w", err)
		}
		if filter == nil {
			filter = bson.D{}
		}
	}
	if skip < 0 {
		skip = 0
	}
	if limit <= 0 {
		limit = 50
	}
	coll := db.Collection(collName)
	opts := options.Find().
		SetSort(bson.D{{Key: "_id", Value: 1}}).
		SetSkip(int64(skip)).
		SetLimit(int64(limit))
	cur, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var raws []bson.Raw
	for cur.Next(ctx) {
		raws = append(raws, append(bson.Raw(nil), cur.Current...))
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	res := buildMongoQueryResult(raws)
	if total, cerr := coll.CountDocuments(ctx, filter); cerr == nil {
		res.Total = total
		res.HasTotal = true
	}
	res.Elapsed = time.Since(t0)
	return res, nil
}

// buildMongoQueryResult turns raw documents into the tabular (union of
// top-level fields, _id first) and JSON views used by the browser.
func buildMongoQueryResult(raws []bson.Raw) *MongoQueryResult {
	res := &MongoQueryResult{}

	// Columns: _id first, then other top-level fields in first-seen order.
	seen := map[string]bool{"_id": true}
	cols := []string{"_id"}
	colIndex := map[string]int{"_id": 0}
	for _, raw := range raws {
		elems, err := raw.Elements()
		if err != nil {
			continue
		}
		for _, el := range elems {
			if !seen[el.Key()] {
				seen[el.Key()] = true
				colIndex[el.Key()] = len(cols)
				cols = append(cols, el.Key())
			}
		}
	}
	res.Columns = cols
	res.Rows = make([][]Value, len(raws))
	res.Docs = make([]MongoDocument, len(raws))
	for i, raw := range raws {
		row := make([]Value, len(cols))
		for c := range row {
			row[c] = Value{Null: true, Text: "NULL"}
		}
		idJSON := ""
		elems, _ := raw.Elements()
		for _, el := range elems {
			idx := colIndex[el.Key()]
			row[idx] = mongoValueFromRaw(el.Value())
			if el.Key() == "_id" {
				idJSON = mongoIDJSON(el.Value())
			}
		}
		res.Rows[i] = row
		pretty := ""
		if data, err := bson.MarshalExtJSONIndent(raw, false, false, "", "  "); err == nil {
			pretty = string(data)
		}
		res.Docs[i] = MongoDocument{ID: idJSON, JSON: pretty, Raw: raw}
	}
	return res
}

// AggregateDocuments runs an aggregation pipeline written as a relaxed
// Extended JSON array (for example [{"$match": {"age": {"$gt": 30}}},
// {"$group": {"_id": null, "n": {"$sum": 1}}}]) and returns up to limit
// documents (default 500). Truncated reports whether more rows were produced.
func (s *MongoSession) AggregateDocuments(ctx context.Context, dbName, collName, pipelineJSON string, limit int) (*MongoQueryResult, error) {
	t0 := time.Now()
	db, err := s.database(dbName)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(pipelineJSON)
	if trimmed == "" || !strings.HasPrefix(trimmed, "[") {
		return nil, errors.New("the pipeline must be a JSON array of stages, e.g. [{\"$match\": {}}]")
	}
	var pipeline mongo.Pipeline
	if err := bson.UnmarshalExtJSON([]byte(trimmed), false, &pipeline); err != nil {
		return nil, fmt.Errorf("invalid pipeline JSON: %w", err)
	}
	if limit <= 0 {
		limit = 500
	}
	cur, err := db.Collection(collName).Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var raws []bson.Raw
	truncated := false
	for cur.Next(ctx) {
		if len(raws) >= limit {
			truncated = true
			break
		}
		raws = append(raws, append(bson.Raw(nil), cur.Current...))
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	res := buildMongoQueryResult(raws)
	res.Truncated = truncated
	res.Elapsed = time.Since(t0)
	return res, nil
}

// CreateIndex creates an index on keysJSON (a relaxed Extended JSON object
// such as {"email": 1} or {"createdAt": -1, "name": 1}). An empty name lets
// MongoDB generate the index name.
func (s *MongoSession) CreateIndex(ctx context.Context, dbName, collName, keysJSON, name string, unique bool) error {
	db, err := s.database(dbName)
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(keysJSON)
	if trimmed == "" {
		return errors.New("enter the index keys, e.g. {\"email\": 1}")
	}
	var keys bson.D
	if err := bson.UnmarshalExtJSON([]byte(trimmed), false, &keys); err != nil {
		return fmt.Errorf("invalid index keys JSON: %w", err)
	}
	if len(keys) == 0 {
		return errors.New("the index needs at least one field")
	}
	opts := options.Index().SetUnique(unique)
	if n := strings.TrimSpace(name); n != "" {
		opts.SetName(n)
	}
	_, err = db.Collection(collName).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: keys, Options: opts})
	return err
}

// DropIndex drops one index by name. The mandatory _id index cannot be
// dropped.
func (s *MongoSession) DropIndex(ctx context.Context, dbName, collName, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("index name is required")
	}
	if name == "_id_" {
		return errors.New("the _id index cannot be dropped")
	}
	db, err := s.database(dbName)
	if err != nil {
		return err
	}
	_, err = db.Collection(collName).Indexes().DropOne(ctx, name)
	return err
}

// parseMongoDocument parses relaxed Extended JSON into a BSON document.
func parseMongoDocument(docJSON string) (bson.D, error) {
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(strings.TrimSpace(docJSON)), false, &doc); err != nil {
		return nil, fmt.Errorf("invalid document JSON: %w", err)
	}
	if doc == nil {
		return nil, errors.New("a document must be a JSON object")
	}
	return doc, nil
}

// InsertDocument inserts a document written as relaxed Extended JSON.
func (s *MongoSession) InsertDocument(ctx context.Context, dbName, collName, docJSON string) error {
	db, err := s.database(dbName)
	if err != nil {
		return err
	}
	doc, err := parseMongoDocument(docJSON)
	if err != nil {
		return err
	}
	_, err = db.Collection(collName).InsertOne(ctx, doc)
	return err
}

// ReplaceDocument replaces the document with the given _id (canonical
// Extended JSON) by docJSON.
func (s *MongoSession) ReplaceDocument(ctx context.Context, dbName, collName, idJSON, docJSON string) error {
	db, err := s.database(dbName)
	if err != nil {
		return err
	}
	id, err := parseMongoID(idJSON)
	if err != nil {
		return err
	}
	doc, err := parseMongoDocument(docJSON)
	if err != nil {
		return err
	}
	res, err := db.Collection(collName).ReplaceOne(ctx, bson.D{{Key: "_id", Value: id}}, doc)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return errors.New("the document no longer exists")
	}
	return nil
}

// DeleteDocuments deletes documents by their _id values (canonical Extended
// JSON).
func (s *MongoSession) DeleteDocuments(ctx context.Context, dbName, collName string, idJSONs []string) (int64, error) {
	if len(idJSONs) == 0 {
		return 0, nil
	}
	db, err := s.database(dbName)
	if err != nil {
		return 0, err
	}
	ids := make(bson.A, 0, len(idJSONs))
	for _, s := range idJSONs {
		id, err := parseMongoID(s)
		if err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	res, err := db.Collection(collName).DeleteMany(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// MongoCollectionStats summarizes storage and document count for a collection.
type MongoCollectionStats struct {
	Namespace   string `json:"namespace"`
	Documents   int64  `json:"documents"`
	DataSize    int64  `json:"dataSize"`
	StorageSize int64  `json:"storageSize"`
	IndexSize   int64  `json:"indexSize"`
	AvgDocSize  int64  `json:"avgDocSize"`
	Indexes     int64  `json:"indexes"`
	Capped      bool   `json:"capped,omitempty"`
	View        bool   `json:"view,omitempty"`
}

func validateMongoCollection(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("collection name is required")
	}
	if strings.ContainsAny(name, "\x00$") {
		return errors.New("collection name contains invalid characters")
	}
	return nil
}

// CreateCollection creates a collection in dbName.
func (s *MongoSession) CreateCollection(ctx context.Context, dbName, name string) error {
	if err := validateMongoCollection(name); err != nil {
		return err
	}
	db, err := s.database(dbName)
	if err != nil {
		return err
	}
	return db.CreateCollection(ctx, strings.TrimSpace(name))
}

// DropCollection drops a collection in dbName.
func (s *MongoSession) DropCollection(ctx context.Context, dbName, name string) error {
	if err := validateMongoCollection(name); err != nil {
		return err
	}
	db, err := s.database(dbName)
	if err != nil {
		return err
	}
	return db.Collection(strings.TrimSpace(name)).Drop(ctx)
}

// RenameCollection renames a collection without dropping an existing target.
func (s *MongoSession) RenameCollection(ctx context.Context, dbName, oldName, newName string) error {
	if err := validateMongoCollection(oldName); err != nil {
		return err
	}
	if err := validateMongoCollection(newName); err != nil {
		return err
	}
	oldName, newName = strings.TrimSpace(oldName), strings.TrimSpace(newName)
	if oldName == newName {
		return errors.New("the new collection name is the same as the current name")
	}
	cmd := bson.D{
		{Key: "renameCollection", Value: dbName + "." + oldName},
		{Key: "to", Value: dbName + "." + newName},
		{Key: "dropTarget", Value: false},
	}
	return s.client.Database("admin").RunCommand(ctx, cmd).Err()
}

// CollectionStats reads collStats for a collection.
func (s *MongoSession) CollectionStats(ctx context.Context, dbName, name string) (MongoCollectionStats, error) {
	if err := validateMongoCollection(name); err != nil {
		return MongoCollectionStats{}, err
	}
	db, err := s.database(dbName)
	if err != nil {
		return MongoCollectionStats{}, err
	}
	var raw struct {
		Namespace   string `bson:"ns"`
		Count       int64  `bson:"count"`
		Size        int64  `bson:"size"`
		StorageSize int64  `bson:"storageSize"`
		TotalIndex  int64  `bson:"totalIndexSize"`
		AvgObjSize  int64  `bson:"avgObjSize"`
		NIndexes    int64  `bson:"nindexes"`
		Capped      bool   `bson:"capped"`
	}
	if err := db.RunCommand(ctx, bson.D{{Key: "collStats", Value: strings.TrimSpace(name)}}).Decode(&raw); err != nil {
		return MongoCollectionStats{}, err
	}
	return MongoCollectionStats{
		Namespace: raw.Namespace, Documents: raw.Count, DataSize: raw.Size,
		StorageSize: raw.StorageSize, IndexSize: raw.TotalIndex, AvgDocSize: raw.AvgObjSize,
		Indexes: raw.NIndexes, Capped: raw.Capped,
	}, nil
}
