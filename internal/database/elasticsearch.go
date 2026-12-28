package database

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ESIndex is one Elasticsearch index shown in the sidebar.
type ESIndex struct {
	Name      string `json:"name"`
	Health    string `json:"health,omitempty"`
	Status    string `json:"status,omitempty"`
	DocsCount int64  `json:"docsCount"`
	StoreSize string `json:"storeSize,omitempty"`
	UUID      string `json:"uuid,omitempty"`
}

// ESDocument is one hit from an Elasticsearch search.
type ESDocument struct {
	Index  string          `json:"index"`
	ID     string          `json:"id"`
	Source json.RawMessage `json:"source"`
}

// ESSearchResult is one page of documents returned by Elasticsearch.
type ESSearchResult struct {
	Columns    []string
	Rows       [][]Value
	Docs       []ESDocument
	Total      int64
	TotalKnown bool
	Relation   string
	TookMS     int64
}

// ESSession is a live HTTP connection to an Elasticsearch/OpenSearch cluster.
type ESSession struct {
	cfg    Config
	base   string
	client *http.Client
	user   string
	pass   string
	apiKey string
}

func (s *ESSession) Config() Config { return s.cfg }

func (s *ESSession) Close() error {
	if s != nil && s.client != nil {
		s.client.CloseIdleConnections()
	}
	return nil
}

// OpenES connects to an Elasticsearch-compatible HTTP endpoint and verifies
// the connection with the root cluster information request.
func OpenES(ctx context.Context, cfg Config) (*ESSession, error) {
	cfg = cfg.normalized()
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port == 0 {
		port = 9200
	}
	scheme := "http"
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
	mode := strings.ToLower(strings.TrimSpace(cfg.SSLMode))
	if mode == "require" || mode == "verify-full" || mode == "verify-ca" || mode == "skip-verify" {
		scheme = "https"
		if mode == "require" || mode == "verify-ca" || mode == "skip-verify" {
			tr.TLSClientConfig = insecureTLSConfig()
		}
	}
	params := ParseParams(cfg.Params)
	apiKey := strings.TrimSpace(params["apiKey"])
	if apiKey == "" {
		apiKey = strings.TrimSpace(params["api_key"])
	}
	s := &ESSession{
		cfg:    cfg,
		base:   scheme + "://" + host + ":" + strconv.Itoa(port),
		client: &http.Client{Transport: tr, Timeout: 30 * time.Second},
		user:   cfg.User,
		pass:   cfg.Password,
		apiKey: apiKey,
	}
	pingCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if _, err := s.do(pingCtx, http.MethodGet, "/", nil, nil); err != nil {
		return nil, connectionError(cfg, err)
	}
	return s, nil
}

// insecureTLSConfig is defined in elasticsearch_tls.go to keep crypto/tls out
// of the main file imports list on platforms that build with fips settings.

// Ping verifies that the cluster still answers.
func (s *ESSession) Ping(ctx context.Context) error {
	if s == nil || s.client == nil {
		return errors.New("not connected")
	}
	_, err := s.do(ctx, http.MethodGet, "/", nil, nil)
	return err
}

type esClusterInfo struct {
	Name        string `json:"name"`
	ClusterName string `json:"cluster_name"`
	Version     struct {
		Number       string `json:"number"`
		Distribution string `json:"distribution"`
	} `json:"version"`
	Tagline string `json:"tagline"`
}

func (s *ESSession) clusterInfo(ctx context.Context) (*esClusterInfo, error) {
	body, err := s.do(ctx, http.MethodGet, "/", nil, nil)
	if err != nil {
		return nil, err
	}
	var info esClusterInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// Version asks the cluster for its product and version string.
func (s *ESSession) Version(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := s.clusterInfo(ctx)
	if err != nil || info.Version.Number == "" {
		return ""
	}
	label := "Elasticsearch"
	if strings.EqualFold(info.Version.Distribution, "opensearch") || strings.Contains(strings.ToLower(info.Tagline), "opensearch") {
		label = "OpenSearch"
	}
	return label + " " + info.Version.Number
}

func (s *ESSession) do(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, error) {
	u := s.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.apiKey != "" {
		req.Header.Set("Authorization", "ApiKey "+s.apiKey)
	} else if s.user != "" || s.pass != "" {
		req.SetBasicAuth(s.user, s.pass)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, esHTTPError(resp.StatusCode, data)
	}
	return data, nil
}

func esHTTPError(status int, data []byte) error {
	var payload struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(data, &payload); err == nil && len(payload.Error) > 0 {
		var obj struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(payload.Error, &obj); err == nil && (obj.Type != "" || obj.Reason != "") {
			msg := strings.TrimSpace(obj.Type + ": " + obj.Reason)
			msg = strings.TrimPrefix(msg, ": ")
			return fmt.Errorf("Elasticsearch HTTP %d: %s", status, msg)
		}
		var text string
		if err := json.Unmarshal(payload.Error, &text); err == nil && strings.TrimSpace(text) != "" {
			return fmt.Errorf("Elasticsearch HTTP %d: %s", status, text)
		}
	}
	text := strings.TrimSpace(string(data))
	if len(text) > 400 {
		text = text[:400]
	}
	if text == "" {
		return fmt.Errorf("Elasticsearch HTTP %d", status)
	}
	return fmt.Errorf("Elasticsearch HTTP %d: %s", status, text)
}

func formatESBytes(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	}
}

// ListIndices returns user-visible indices with health, status, document count
// and store size.
func (s *ESSession) ListIndices(ctx context.Context) ([]ESIndex, error) {
	q := url.Values{}
	q.Set("format", "json")
	q.Set("bytes", "b")
	q.Set("h", "index,health,status,docs.count,store.size,uuid")
	body, err := s.do(ctx, http.MethodGet, "/_cat/indices", q, nil)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Index  string `json:"index"`
		Health string `json:"health"`
		Status string `json:"status"`
		Docs   string `json:"docs.count"`
		Size   string `json:"store.size"`
		UUID   string `json:"uuid"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	out := make([]ESIndex, 0, len(raw))
	for _, r := range raw {
		if r.Index == "" || strings.HasPrefix(r.Index, ".") {
			continue
		}
		docs, _ := strconv.ParseInt(strings.TrimSpace(r.Docs), 10, 64)
		sizeBytes, _ := strconv.ParseInt(strings.TrimSpace(r.Size), 10, 64)
		out = append(out, ESIndex{
			Name: r.Index, Health: r.Health, Status: r.Status,
			DocsCount: docs, StoreSize: formatESBytes(sizeBytes), UUID: r.UUID,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// IndexMapping returns the pretty-printed mapping JSON of an index.
func (s *ESSession) IndexMapping(ctx context.Context, index string) (string, error) {
	index = strings.TrimSpace(index)
	if index == "" {
		return "", errors.New("index is required")
	}
	body, err := s.do(ctx, http.MethodGet, "/"+url.PathEscape(index)+"/_mapping", nil, nil)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, body, "", "  "); err != nil {
		return string(body), nil
	}
	return buf.String(), nil
}

func esParseObject(raw []byte) ([]string, map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, nil, errors.New("expected a JSON object")
	}
	keys := []string{}
	vals := map[string]json.RawMessage{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, ok := kt.(string)
		if !ok {
			return nil, nil, errors.New("invalid JSON object key")
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, nil, err
		}
		if _, seen := vals[key]; !seen {
			keys = append(keys, key)
		}
		vals[key] = append(json.RawMessage(nil), val...)
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	return keys, vals, nil
}

func esValueFromRaw(raw json.RawMessage) Value {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return Value{Null: true, Text: "NULL"}
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return Value{Raw: s, Text: s}
		}
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(trimmed, &b); err == nil {
			return Value{Raw: b, Text: strconv.FormatBool(b)}
		}
	default:
		text := string(trimmed)
		if strings.ContainsAny(text, ".eE") {
			if f, err := strconv.ParseFloat(text, 64); err == nil {
				return Value{Raw: f, Text: text}
			}
		} else if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return Value{Raw: n, Text: text}
		}
	}
	text := string(trimmed)
	if len(trimmed) > 1 && (trimmed[0] == '{' || trimmed[0] == '[') {
		var compact bytes.Buffer
		if json.Compact(&compact, trimmed) == nil {
			text = compact.String()
		}
	}
	return Value{Raw: text, Text: text}
}

func esHasSearchKey(obj map[string]json.RawMessage) bool {
	for _, k := range []string{"query", "sort", "aggs", "aggregations", "post_filter", "highlight", "_source", "fields", "explain", "profile", "collapse", "search_after", "script_fields", "runtime_mappings", "min_score"} {
		if _, ok := obj[k]; ok {
			return true
		}
	}
	return false
}

// SearchDocuments runs a search for index. queryBody may be a full search body
// (for example {"query":{"match_all":{}},"sort":[...]}) or a bare query
// object (for example {"term":{"status.keyword":"paid"}}).
func (s *ESSession) SearchDocuments(ctx context.Context, index, queryBody string, from, size int) (*ESSearchResult, error) {
	index = strings.TrimSpace(index)
	if index == "" {
		return nil, errors.New("index is required")
	}
	if from < 0 {
		from = 0
	}
	if size <= 0 {
		size = 20
	}
	body := map[string]any{}
	trimmed := strings.TrimSpace(queryBody)
	if trimmed == "" {
		body["query"] = map[string]any{"match_all": map[string]any{}}
	} else {
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		var parsed map[string]json.RawMessage
		if err := dec.Decode(&parsed); err != nil || parsed == nil {
			if err == nil {
				err = errors.New("query must be a JSON object")
			}
			return nil, fmt.Errorf("invalid Elasticsearch query JSON: %w", err)
		}
		if esHasSearchKey(parsed) {
			for k, v := range parsed {
				body[k] = v
			}
		} else {
			body["query"] = parsed
		}
	}
	body["from"] = from
	body["size"] = size
	body["track_total_hits"] = true
	if _, ok := body["sort"]; !ok {
		body["sort"] = []any{map[string]any{"_doc": "asc"}}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	respBody, err := s.do(ctx, http.MethodPost, "/"+url.PathEscape(index)+"/_search", nil, payload)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Took int64 `json:"took"`
		Hits struct {
			Total json.RawMessage `json:"total"`
			Hits  []struct {
				Index  string          `json:"_index"`
				ID     string          `json:"_id"`
				Source json.RawMessage `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, err
	}
	res := &ESSearchResult{TookMS: resp.Took}
	totalRaw := bytes.TrimSpace(resp.Hits.Total)
	if len(totalRaw) > 0 {
		if totalRaw[0] == '{' {
			var t struct {
				Value    int64  `json:"value"`
				Relation string `json:"relation"`
			}
			if err := json.Unmarshal(totalRaw, &t); err == nil {
				res.Total = t.Value
				res.Relation = t.Relation
				res.TotalKnown = true
			}
		} else {
			var n int64
			if err := json.Unmarshal(totalRaw, &n); err == nil {
				res.Total = n
				res.Relation = "eq"
				res.TotalKnown = true
			}
		}
	}
	cols := []string{"_id"}
	seen := map[string]bool{"_id": true}
	type parsedHit struct {
		keys []string
		vals map[string]json.RawMessage
	}
	parsed := make([]parsedHit, len(resp.Hits.Hits))
	for i, h := range resp.Hits.Hits {
		src := bytes.TrimSpace(h.Source)
		if len(src) == 0 || bytes.Equal(src, []byte("null")) {
			src = json.RawMessage("{}")
		}
		keys, vals, err := esParseObject(src)
		if err != nil {
			keys, vals = nil, map[string]json.RawMessage{}
		}
		for _, k := range keys {
			if !seen[k] {
				seen[k] = true
				cols = append(cols, k)
			}
		}
		parsed[i] = parsedHit{keys: keys, vals: vals}
		res.Docs = append(res.Docs, ESDocument{Index: h.Index, ID: h.ID, Source: src})
	}
	res.Columns = cols
	for i, h := range resp.Hits.Hits {
		row := make([]Value, len(cols))
		row[0] = Value{Raw: h.ID, Text: h.ID}
		for ci, col := range cols[1:] {
			if raw, ok := parsed[i].vals[col]; ok {
				row[ci+1] = esValueFromRaw(raw)
			} else {
				row[ci+1] = Value{Null: true, Text: "NULL"}
			}
		}
		res.Rows = append(res.Rows, row)
	}
	return res, nil
}

// SaveDocument creates or replaces a document. When id is empty the _id field
// inside docJSON is used if present, otherwise Elasticsearch generates one.
func (s *ESSession) SaveDocument(ctx context.Context, index, id, docJSON string) (string, error) {
	index = strings.TrimSpace(index)
	if index == "" {
		return "", errors.New("index is required")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(docJSON), &raw); err != nil || raw == nil {
		if err == nil {
			err = errors.New("document must be a JSON object")
		}
		return "", fmt.Errorf("invalid document JSON: %w", err)
	}
	if id == "" {
		if idRaw, ok := raw["_id"]; ok {
			var s string
			if json.Unmarshal(idRaw, &s) == nil {
				id = strings.TrimSpace(s)
			}
		}
	}
	delete(raw, "_id")
	payload, err := json.Marshal(raw)
	if err != nil {
		return "", err
	}
	method, path := http.MethodPost, "/"+url.PathEscape(index)+"/_doc"
	if id != "" {
		method = http.MethodPut
		path += "/" + url.PathEscape(id)
	}
	body, err := s.do(ctx, method, path, url.Values{"refresh": []string{"true"}}, payload)
	if err != nil {
		return "", err
	}
	var resp struct {
		ID string `json:"_id"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return id, nil
	}
	if resp.ID != "" {
		return resp.ID, nil
	}
	return id, nil
}

// DeleteDocuments deletes documents by _id using a single bulk request.
func (s *ESSession) DeleteDocuments(ctx context.Context, index string, ids []string) (int, error) {
	index = strings.TrimSpace(index)
	if index == "" {
		return 0, errors.New("index is required")
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var buf bytes.Buffer
	for _, id := range ids {
		doc := map[string]any{"delete": map[string]any{"_index": index, "_id": id}}
		line, _ := json.Marshal(doc)
		buf.Write(line)
		buf.WriteByte('\n')
	}
	body, err := s.do(ctx, http.MethodPost, "/_bulk", url.Values{"refresh": []string{"true"}}, buf.Bytes())
	if err != nil {
		return 0, err
	}
	var resp struct {
		Errors bool `json:"errors"`
		Items  []map[string]struct {
			ID     string `json:"_id"`
			Status int    `json:"status"`
			Error  *struct {
				Type   string `json:"type"`
				Reason string `json:"reason"`
			} `json:"error"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return len(ids), nil
	}
	if resp.Errors {
		for _, item := range resp.Items {
			for _, r := range item {
				if r.Error != nil {
					return 0, fmt.Errorf("delete %s failed: %s: %s", r.ID, r.Error.Type, r.Error.Reason)
				}
			}
		}
		return 0, errors.New("Elasticsearch bulk delete reported errors")
	}
	return len(ids), nil
}

// CreateIndex creates an index with an optional settings/mappings body.
func (s *ESSession) CreateIndex(ctx context.Context, name, body string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("index name is required")
	}
	if strings.ContainsAny(name, " \t\r\n/\\") {
		return errors.New("index name must not contain spaces or slashes")
	}
	payload := []byte("{}")
	if trimmed := strings.TrimSpace(body); trimmed != "" {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return fmt.Errorf("invalid index settings/mappings JSON: %w", err)
		}
		payload = []byte(trimmed)
	}
	_, err := s.do(ctx, http.MethodPut, "/"+url.PathEscape(name), nil, payload)
	return err
}

// DeleteIndex deletes an index.
func (s *ESSession) DeleteIndex(ctx context.Context, index string) error {
	index = strings.TrimSpace(index)
	if index == "" {
		return errors.New("index name is required")
	}
	_, err := s.do(ctx, http.MethodDelete, "/"+url.PathEscape(index), nil, nil)
	return err
}
