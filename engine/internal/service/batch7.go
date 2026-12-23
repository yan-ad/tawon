package service

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/manifest"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - Connection URI Quick-Parser

// ParseConnectionURI parses standard database URIs (postgres://, mysql://, mongodb+srv://,
// redis://, rediss://, sqlserver://, clickhouse://, oracle://, http(s)://, sqlite://)
// into a ready-to-save ConnectionConfig.
func (s *Service) ParseConnectionURI(rawURI string) (*types.ConnectionConfig, error) {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return nil, fmt.Errorf("connection URI is required")
	}

	// Local SQLite file shortcut
	if strings.HasPrefix(trimmed, "sqlite://") || strings.HasPrefix(trimmed, "sqlite3://") {
		p := strings.TrimPrefix(strings.TrimPrefix(trimmed, "sqlite://"), "sqlite3://")
		return &types.ConnectionConfig{
			Name:        filepath.Base(p),
			Engine:      types.EngineSQLite,
			FilePath:    p,
			Database:    "main",
			Environment: types.EnvDevelopment,
		}, nil
	}

	// tawon://connect?engine=postgres&host=...&port=...&db=...&user=...&name=... deep link
	if strings.HasPrefix(strings.ToLower(trimmed), "tawon://") {
		return parseTawonDeepLink(trimmed)
	}

	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" {
		return nil, fmt.Errorf("invalid connection URI %q", trimmed)
	}

	scheme := strings.ToLower(u.Scheme)
	var (
		engine    types.EngineKind
		enableTLS bool
		keepURI   bool
	)

	switch scheme {
	case "postgres", "postgresql":
		engine = types.EnginePostgres
	case "mysql", "mariadb":
		engine = types.EngineMySQL
	case "sqlserver", "mssql":
		engine = types.EngineSQLServer
	case "clickhouse":
		engine = types.EngineClickHouse
	case "oracle":
		engine = types.EngineOracle
	case "redis":
		engine = types.EngineRedis
	case "rediss":
		engine = types.EngineRedis
		enableTLS = true
	case "mongodb":
		engine = types.EngineMongoDB
		keepURI = true
	case "mongodb+srv":
		engine = types.EngineMongoDB
		enableTLS = true
		keepURI = true
	case "http":
		engine = types.EngineElasticsearch
		keepURI = true
	case "https":
		engine = types.EngineElasticsearch
		enableTLS = true
		keepURI = true
	case "cockroachdb", "redshift", "questdb", "tidb", "starrocks", "dolt", "trino", "meilisearch", "qdrant", "influxdb", "couchdb":
		engine = types.EngineKind(scheme)
	case "doris":
		engine = types.EngineStarRocks
	case "presto":
		engine = types.EngineTrino
	case "libsql":
		engine = types.EngineLibSQL
		enableTLS = u.Query().Get("tls") != "0"
	default:
		return nil, fmt.Errorf("unsupported URI scheme %q", u.Scheme)
	}
	if hosted, ok := hostedEngine(u.Hostname()); ok {
		engine = hosted
		keepURI = false
	}

	spec, _ := manifest.Lookup(engine)
	host := u.Hostname()
	if host == "" {
		host = "127.0.0.1"
	}
	port := spec.DefaultPort
	if enableTLS && (scheme == "libsql" || scheme == "https" && !keepURI) {
		port = 443
	}
	if ps := u.Port(); ps != "" {
		if parsed, err := strconv.Atoi(ps); err == nil {
			port = parsed
		}
	}

	var username, password string
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
	}
	if token := u.Query().Get("authToken"); token != "" && engine == types.EngineLibSQL {
		password = token
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	q := u.Query()
	if dbName == "" {
		if qdb := q.Get("database"); qdb != "" {
			dbName = qdb
		} else {
			dbName = spec.DefaultDB
		}
	}
	if sslMode := strings.ToLower(q.Get("sslmode")); sslMode == "require" || sslMode == "verify-ca" || sslMode == "verify-full" {
		enableTLS = true
	}
	if strings.EqualFold(q.Get("tls"), "true") || strings.EqualFold(q.Get("ssl"), "true") {
		enableTLS = true
	}

	name := host
	if dbName != "" {
		name = fmt.Sprintf("%s (%s)", dbName, host)
	}
	cfg := &types.ConnectionConfig{
		Name:        name,
		Engine:      engine,
		Host:        host,
		Port:        port,
		Database:    dbName,
		Username:    username,
		Password:    password,
		Environment: types.EnvDevelopment,
	}
	if keepURI {
		cfg.URI = trimmed
	}
	if enableTLS {
		cfg.TLS = &types.TLSConfig{Enabled: true, Mode: "require"}
	}
	return cfg, nil
}

// hostedEngine recognizes cloud services that share a URI scheme with another engine.
func hostedEngine(host string) (types.EngineKind, bool) {
	host = strings.ToLower(host)
	for suffix, engine := range map[string]types.EngineKind{
		".cockroachlabs.cloud":    types.EngineCockroachDB,
		".redshift.amazonaws.com": types.EngineRedshift,
		".tidbcloud.com":          types.EngineTiDB,
		".turso.io":               types.EngineLibSQL,
		".cloud.qdrant.io":        types.EngineQdrant,
		".meilisearch.io":         types.EngineMeilisearch,
		".influxdata.com":         types.EngineInfluxDB,
	} {
		if strings.HasSuffix(host, suffix) {
			return engine, true
		}
	}
	return "", false
}

// MARK: - Pro SQL Formatter & Static SQL Linter

func (s *Service) FormatSQL(sqlText string) string {
	return dialect.FormatSQL(sqlText)
}

func (s *Service) LintSQL(sqlText string) []types.LintIssue {
	return dialect.LintSQL(sqlText)
}

// MARK: - Database Users & Roles Inspector

func (s *Service) ListDatabaseUsers(ctx context.Context, connectionID string) ([]types.DatabaseUser, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}

	switch ac.cfg.Engine {
	case types.EngineSQLite:
		return []types.DatabaseUser{
			{
				Name:      "local (embedded)",
				Roles:     []string{"owner"},
				Superuser: true,
				CanLogin:  true,
				Detail:    ac.cfg.FilePath,
			},
		}, nil

	case types.EnginePostgres:
		res, err := ac.session.Query(ctx, ac.cfg.Database, "", `
SELECT rolname, rolsuper, rolcanlogin, rolcreaterole, rolcreatedb
FROM pg_roles
ORDER BY rolsuper DESC, rolname ASC`, 200)
		if err != nil {
			return nil, err
		}
		out := make([]types.DatabaseUser, 0, len(res.Rows))
		for _, row := range res.Rows {
			if len(row) < 5 {
				continue
			}
			var roles []string
			sup := strings.EqualFold(row[1].Display, "true") || row[1].Display == "1"
			canLogin := strings.EqualFold(row[2].Display, "true") || row[2].Display == "1"
			if sup {
				roles = append(roles, "SUPERUSER")
			}
			if strings.EqualFold(row[3].Display, "true") {
				roles = append(roles, "CREATEROLE")
			}
			if strings.EqualFold(row[4].Display, "true") {
				roles = append(roles, "CREATEDB")
			}
			out = append(out, types.DatabaseUser{
				Name:      row[0].Display,
				Roles:     roles,
				Superuser: sup,
				CanLogin:  canLogin,
			})
		}
		return out, nil

	case types.EngineMySQL:
		res, err := ac.session.Query(ctx, ac.cfg.Database, "", `
SELECT User, Host, Super_priv, account_locked
FROM mysql.user
ORDER BY User ASC, Host ASC`, 200)
		if err != nil {
			return nil, err
		}
		out := make([]types.DatabaseUser, 0, len(res.Rows))
		for _, row := range res.Rows {
			if len(row) < 4 {
				continue
			}
			sup := strings.EqualFold(row[2].Display, "Y")
			locked := strings.EqualFold(row[3].Display, "Y")
			var roles []string
			if sup {
				roles = append(roles, "SUPER")
			}
			if locked {
				roles = append(roles, "LOCKED")
			}
			out = append(out, types.DatabaseUser{
				Name:      fmt.Sprintf("%s@%s", row[0].Display, row[1].Display),
				Roles:     roles,
				Superuser: sup,
				CanLogin:  !locked,
			})
		}
		return out, nil

	case types.EngineSQLServer:
		res, err := ac.session.Query(ctx, ac.cfg.Database, "", `
SELECT name, type_desc, is_disabled
FROM sys.server_principals
WHERE type IN ('S', 'U', 'G')
ORDER BY name ASC`, 200)
		if err != nil {
			return nil, err
		}
		out := make([]types.DatabaseUser, 0, len(res.Rows))
		for _, row := range res.Rows {
			if len(row) < 3 {
				continue
			}
			disabled := row[2].Display == "1" || strings.EqualFold(row[2].Display, "true")
			out = append(out, types.DatabaseUser{
				Name:     row[0].Display,
				Roles:    []string{row[1].Display},
				CanLogin: !disabled,
			})
		}
		return out, nil

	case types.EngineClickHouse:
		res, err := ac.session.Query(ctx, ac.cfg.Database, "", `
SELECT name, auth_type, default_roles_list
FROM system.users
ORDER BY name ASC`, 200)
		if err != nil {
			return nil, err
		}
		out := make([]types.DatabaseUser, 0, len(res.Rows))
		for _, row := range res.Rows {
			if len(row) < 3 {
				continue
			}
			out = append(out, types.DatabaseUser{
				Name:     row[0].Display,
				Roles:    []string{row[2].Display},
				CanLogin: true,
				Detail:   row[1].Display,
			})
		}
		return out, nil

	case types.EngineRedis:
		res, err := ac.session.Query(ctx, "", "", "ACL LIST", 100)
		if err != nil {
			return []types.DatabaseUser{{Name: "default", Roles: []string{"all"}, Superuser: true, CanLogin: true}}, nil
		}
		out := make([]types.DatabaseUser, 0, len(res.Rows))
		for _, row := range res.Rows {
			if len(row) == 0 {
				continue
			}
			fields := strings.Fields(row[0].Display)
			if len(fields) >= 2 && strings.EqualFold(fields[0], "user") {
				out = append(out, types.DatabaseUser{
					Name:      fields[1],
					Superuser: strings.Contains(row[0].Display, "+@all"),
					CanLogin:  strings.Contains(row[0].Display, " on "),
					Detail:    row[0].Display,
				})
			}
		}
		return out, nil

	default:
		return []types.DatabaseUser{}, nil
	}
}
