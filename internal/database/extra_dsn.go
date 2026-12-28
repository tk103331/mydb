package database

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/snowflakedb/gosnowflake"
)

// snowflakeDSN builds a gosnowflake DSN from the generic connection fields.
// Host may be an account identifier (including region) or a full
// *.snowflakecomputing.com hostname. Params accepts warehouse, role, schema,
// region, account and additional driver parameters.
func snowflakeDSN(c Config) (driver, dsn string, err error) {
	params := ParseParams(c.Params)
	sf := &gosnowflake.Config{
		User:        c.User,
		Password:    c.Password,
		Port:        c.Port,
		Database:    c.Database,
		Application: "MyDB",
		Params:      map[string]*string{},
	}
	if sf.Port == 0 {
		sf.Port = 443
	}
	host := strings.TrimSpace(c.Host)
	if v := strings.TrimSpace(params["account"]); v != "" {
		sf.Account = strings.TrimSuffix(strings.TrimSuffix(v, ".snowflakecomputing.com"), "/")
		delete(params, "account")
	} else if host != "" {
		if strings.HasSuffix(strings.ToLower(host), ".snowflakecomputing.com") {
			sf.Host = host
			if i := strings.IndexByte(host, '.'); i > 0 {
				sf.Account = host[:i]
			}
		} else {
			sf.Account = strings.TrimSuffix(host, "/")
		}
	}
	if v := strings.TrimSpace(params["warehouse"]); v != "" {
		sf.Warehouse = v
		delete(params, "warehouse")
	}
	if v := strings.TrimSpace(params["role"]); v != "" {
		sf.Role = v
		delete(params, "role")
	}
	if v := strings.TrimSpace(params["schema"]); v != "" {
		sf.Schema = v
		delete(params, "schema")
	}
	if v := strings.TrimSpace(params["region"]); v != "" {
		sf.Region = v
		delete(params, "region")
	}
	for k, v := range params {
		val := v
		sf.Params[k] = &val
	}
	dsn, err = gosnowflake.DSN(sf)
	if err != nil {
		return "", "", err
	}
	return "snowflake", dsn, nil
}

// firebirdDSN builds a Firebird SQL driver DSN. Database is an alias or a
// server-side database path; Params is appended as Firebird connection
// options (for example wire_compress=true or role=app).
func firebirdDSN(c Config) (string, string, error) {
	db := strings.TrimSpace(c.Database)
	if db == "" {
		return "", "", errors.New("Firebird database path is required")
	}
	u := url.URL{
		Scheme: "firebird",
		Host:   net.JoinHostPort(c.Host, fmt.Sprint(c.Port)),
		User:   url.UserPassword(c.User, c.Password),
	}
	path := strings.ReplaceAll(db, "\\", "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u.Path = path
	q := url.Values{}
	for k, v := range ParseParams(c.Params) {
		q.Set(k, v)
	}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return "firebirdsql", u.String(), nil
}

// trinoDSN builds a Trino Go client DSN. Database is catalog or
// catalog/schema; SSLMode selects HTTP or HTTPS (and certificate checking),
// while Params accepts driver DSN options such as accessToken, timezone or
// session_properties=key:value;key2:value2.
func trinoDSN(c Config) (string, string, error) {
	scheme := "http"
	switch c.SSLMode {
	case "require", "verify-ca", "verify-full", "skip-verify":
		scheme = "https"
	}
	if c.Password != "" {
		// The Trino client refuses Basic auth over plaintext HTTP.
		scheme = "https"
	}
	u := url.URL{Scheme: scheme, Host: net.JoinHostPort(c.Host, fmt.Sprint(c.Port))}
	if c.User != "" {
		if c.Password != "" {
			u.User = url.UserPassword(c.User, c.Password)
		} else {
			u.User = url.User(c.User)
		}
	}
	db := strings.Trim(strings.TrimSpace(c.Database), "/")
	if db != "" {
		parts := strings.SplitN(db, "/", 2)
		if len(parts) == 2 {
			u.Path = "/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1])
		} else {
			u.Path = "/" + url.PathEscape(parts[0])
		}
	}
	q := url.Values{}
	q.Set("source", "mydb")
	if scheme == "https" {
		switch c.SSLMode {
		case "require", "skip-verify":
			q.Set("SSLVerification", "NONE")
		case "verify-ca":
			q.Set("SSLVerification", "CA")
		case "verify-full":
			q.Set("SSLVerification", "FULL")
		}
	}
	for k, v := range ParseParams(c.Params) {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return "trino", u.String(), nil
}

func verticaTLSMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "prefer":
		return "prefer"
	case "disable":
		return "none"
	case "require", "skip-verify":
		return "server"
	case "verify-ca", "verify-full":
		return "server-strict"
	default:
		return "prefer"
	}
}

// verticaDSN builds a vertica-sql-go DSN. Database is the Vertica database
// name and Params accepts driver options such as connection_load_balance=1.
func verticaDSN(c Config) (string, string, error) {
	u := url.URL{
		Scheme: "vertica",
		Host:   net.JoinHostPort(c.Host, fmt.Sprint(c.Port)),
		Path:   "/" + strings.TrimSpace(c.Database),
		User:   url.UserPassword(c.User, c.Password),
	}
	q := url.Values{}
	for k, v := range ParseParams(c.Params) {
		q.Set(k, v)
	}
	if q.Get("tlsmode") == "" {
		q.Set("tlsmode", verticaTLSMode(c.SSLMode))
	}
	u.RawQuery = q.Encode()
	return "vertica", u.String(), nil
}

// hanaDSN builds a SAP go-hdb DSN. Database maps to databaseName (tenant
// database); Params accepts timeout, defaultSchema (also accepted as
// schema=...), TLSRootCAFile and other go-hdb DSN options.
func hanaDSN(c Config) (string, string, error) {
	u := url.URL{
		Scheme: "hdb",
		Host:   net.JoinHostPort(c.Host, fmt.Sprint(c.Port)),
		User:   url.UserPassword(c.User, c.Password),
	}
	q := url.Values{}
	for k, v := range ParseParams(c.Params) {
		if k == "schema" {
			q.Set("defaultSchema", v)
			continue
		}
		q.Set(k, v)
	}
	if c.Database != "" && q.Get("databaseName") == "" {
		q.Set("databaseName", c.Database)
	}
	switch c.SSLMode {
	case "require", "skip-verify":
		if q.Get("TLSServerName") == "" && q.Get("TLSRootCAFile") == "" {
			q.Set("TLSInsecureSkipVerify", "true")
		}
	case "verify-ca", "verify-full":
		if q.Get("TLSServerName") == "" {
			q.Set("TLSServerName", c.Host)
		}
	}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return "hdb", u.String(), nil
}

// databricksDSN builds a Databricks SQL driver DSN. Password is a personal
// access token and the URL user is "token" (or the configured user). The
// HTTP warehouse path comes from Params httpPath=... or from Database when it
// starts with "/". Catalog can be supplied as Database, Params catalog=..., or
// both; schema and other driver options come from Params.
func databricksDSN(c Config) (string, string, error) {
	params := ParseParams(c.Params)
	httpPath := strings.TrimSpace(params["httpPath"])
	if httpPath == "" {
		httpPath = strings.TrimSpace(params["http_path"])
	}
	delete(params, "httpPath")
	delete(params, "http_path")
	catalog := strings.TrimSpace(params["catalog"])
	db := strings.TrimSpace(c.Database)
	if httpPath == "" && strings.HasPrefix(db, "/") {
		httpPath = db
		db = ""
	}
	if catalog == "" && db != "" {
		catalog = db
	}
	u := url.URL{Scheme: "https", Host: net.JoinHostPort(c.Host, fmt.Sprint(c.Port))}
	useParamsAuth := params["accessToken"] != "" || params["authType"] != "" ||
		params["clientID"] != "" || params["clientId"] != "" || params["clientSecret"] != ""
	if c.Password != "" && !useParamsAuth {
		user := strings.TrimSpace(c.User)
		if user == "" {
			user = "token"
		}
		u.User = url.UserPassword(user, c.Password)
	}
	if httpPath != "" {
		if !strings.HasPrefix(httpPath, "/") {
			httpPath = "/" + httpPath
		}
		u.Path = httpPath
	}
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	if catalog != "" && q.Get("catalog") == "" {
		q.Set("catalog", catalog)
	}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return "databricks", u.String(), nil
}

func escapeExasolParam(v string) string {
	return strings.ReplaceAll(v, ";", `\;`)
}

// exasolDSN builds an Exasol Go driver DSN. Database maps to the initial
// schema when not supplied through Params; Params accepts Exasol driver
// properties such as fetchsize, querytimeout or certificatefingerprint.
func exasolDSN(c Config) (string, string, error) {
	params := ParseParams(c.Params)
	var b strings.Builder
	fmt.Fprintf(&b, "exa:%s:%d;user=%s;password=%s;clientname=MyDB;",
		c.Host, c.Port, escapeExasolParam(c.User), escapeExasolParam(c.Password))
	if c.Database != "" && params["schema"] == "" {
		fmt.Fprintf(&b, "schema=%s;", escapeExasolParam(c.Database))
	}
	switch c.SSLMode {
	case "disable":
		b.WriteString("encryption=0;")
	case "require":
		b.WriteString("encryption=1;validateservercertificate=0;")
	case "verify-full":
		b.WriteString("encryption=1;validateservercertificate=1;")
	}
	for k, v := range params {
		fmt.Fprintf(&b, "%s=%s;", k, escapeExasolParam(v))
	}
	return "exasol", strings.TrimRight(b.String(), ";"), nil
}

// monetDBDSN builds a MonetDB-Go DSN in the driver's
// user:password@host:port/database form.
func monetDBDSN(c Config) (string, string, error) {
	db := strings.TrimPrefix(strings.TrimSpace(c.Database), "/")
	if db == "" {
		return "", "", errors.New("MonetDB database name is required")
	}
	return "monetdb", fmt.Sprintf("%s:%s@%s/%s", c.User, c.Password, net.JoinHostPort(c.Host, fmt.Sprint(c.Port)), db), nil
}

// libsqlDSN builds a Turso/libSQL client DSN. The password maps to the
// jwt query parameter when no explicit token parameter is set.
func libsqlDSN(c Config) (string, string, error) {
	u := url.URL{Scheme: "libsql", Host: net.JoinHostPort(c.Host, fmt.Sprint(c.Port))}
	q := url.Values{}
	for k, v := range ParseParams(c.Params) {
		q.Set(k, v)
	}
	if q.Get("jwt") == "" && q.Get("authToken") == "" && q.Get("auth_token") == "" && c.Password != "" {
		q.Set("jwt", c.Password)
	}
	if c.SSLMode == "disable" {
		q.Set("tls", "0")
	}
	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return "libsql", u.String(), nil
}

// prestoDSN builds a presto-go-client DSN. Database is catalog or
// catalog/schema; Params accepts Presto driver options such as
// session_properties=key=value,...
func prestoDSN(c Config) (string, string, error) {
	scheme := "http"
	if c.SSLMode != "" && c.SSLMode != "disable" {
		scheme = "https"
	}
	if c.Password != "" {
		scheme = "https"
	}
	u := url.URL{Scheme: scheme, Host: net.JoinHostPort(c.Host, fmt.Sprint(c.Port))}
	if c.User != "" {
		if c.Password != "" {
			u.User = url.UserPassword(c.User, c.Password)
		} else {
			u.User = url.User(c.User)
		}
	}
	params := ParseParams(c.Params)
	q := url.Values{}
	q.Set("source", "mydb")
	db := strings.Trim(strings.TrimSpace(c.Database), "/")
	if db != "" {
		parts := strings.SplitN(db, "/", 2)
		if parts[0] != "" {
			q.Set("catalog", parts[0])
		}
		if len(parts) == 2 && parts[1] != "" {
			q.Set("schema", parts[1])
		}
	}
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return "presto", u.String(), nil
}

// athenaDSN builds an athenadriver DSN. Host is the AWS region and
// Params requires outputBucket=s3://bucket/prefix (or s3=...). Database is the
// Athena database (default "default"); User/Password map to AWS access key ID
// and secret access key, while region, outputBucket and remaining driver
// options can also be placed in Params.
func athenaDSN(c Config) (string, string, error) {
	params := ParseParams(c.Params)
	bucket := strings.TrimSpace(params["outputBucket"])
	if bucket == "" {
		bucket = strings.TrimSpace(params["output_bucket"])
	}
	if bucket == "" {
		bucket = strings.TrimSpace(params["s3"])
	}
	delete(params, "outputBucket")
	delete(params, "output_bucket")
	delete(params, "s3")
	if bucket == "" {
		return "", "", errors.New("Athena requires outputBucket=s3://bucket/prefix in Params")
	}
	bucket = strings.TrimPrefix(bucket, "s3://")
	host, prefix, _ := strings.Cut(bucket, "/")
	if host == "" {
		return "", "", errors.New("Athena outputBucket must include an S3 bucket")
	}
	u := url.URL{Scheme: "s3", Host: host}
	if prefix != "" {
		u.Path = "/" + strings.TrimPrefix(prefix, "/")
	}
	region := strings.TrimSpace(params["region"])
	if region == "" {
		region = strings.TrimSpace(c.Host)
	}
	if region == "" {
		return "", "", errors.New("Athena region is required; set Host to the AWS region or add region=... to Params")
	}
	delete(params, "region")
	accessID := strings.TrimSpace(params["accessID"])
	if accessID == "" {
		accessID = strings.TrimSpace(c.User)
	}
	delete(params, "accessID")
	secret := params["secretAccessKey"]
	if secret == "" {
		secret = c.Password
	}
	delete(params, "secretAccessKey")
	q := url.Values{}
	db := strings.TrimSpace(c.Database)
	if db == "" {
		db = "default"
	}
	q.Set("db", db)
	q.Set("region", region)
	if accessID != "" {
		q.Set("accessID", accessID)
	}
	if secret != "" {
		q.Set("secretAccessKey", secret)
	}
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return "awsathena", u.String(), nil
}
