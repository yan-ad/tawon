package service

import (
	"bufio"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/manifest"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - tawon:// Deep-Link Parser

func parseTawonDeepLink(rawURI string) (*types.ConnectionConfig, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return nil, fmt.Errorf("invalid tawon:// link: %w", err)
	}
	q := u.Query()
	engineRaw := strings.ToLower(strings.TrimSpace(q.Get("engine")))
	if engineRaw == "" {
		engineRaw = strings.ToLower(strings.TrimSpace(q.Get("type")))
	}
	engine := mapExternalEngineKind(engineRaw)
	if engine == "" {
		return nil, fmt.Errorf("tawon:// link missing or unsupported engine %q", engineRaw)
	}
	spec, _ := manifest.Lookup(engine)
	port := spec.DefaultPort
	if ps := strings.TrimSpace(q.Get("port")); ps != "" {
		if p, err := strconv.Atoi(ps); err == nil && p > 0 {
			port = p
		}
	}
	host := strings.TrimSpace(q.Get("host"))
	if host == "" && engine != types.EngineSQLite {
		host = "127.0.0.1"
	}
	db := strings.TrimSpace(q.Get("db"))
	if db == "" {
		db = strings.TrimSpace(q.Get("database"))
	}
	if db == "" {
		db = spec.DefaultDB
	}
	name := strings.TrimSpace(q.Get("name"))
	if name == "" {
		if host != "" {
			name = fmt.Sprintf("%s (%s)", db, host)
		} else {
			name = spec.Label
		}
	}
	env := types.EnvDevelopment
	switch strings.ToLower(strings.TrimSpace(q.Get("env"))) {
	case "prod", "production":
		env = types.EnvProduction
	case "stg", "staging":
		env = types.EnvStaging
	}
	cfg := &types.ConnectionConfig{
		Name:        name,
		Engine:      engine,
		Host:        host,
		Port:        port,
		Database:    db,
		Username:    strings.TrimSpace(q.Get("user")),
		FilePath:    strings.TrimSpace(q.Get("file")),
		Folder:      strings.TrimSpace(q.Get("folder")),
		ReadOnly:    strings.EqualFold(q.Get("readonly"), "true") || q.Get("readonly") == "1",
		Environment: env,
	}
	if strings.EqualFold(q.Get("tls"), "true") || strings.EqualFold(q.Get("ssl"), "true") {
		cfg.TLS = &types.TLSConfig{Enabled: true}
	}
	return cfg, nil
}

// MARK: - ~/.ssh/config Host Discovery

// DiscoverSSHConfigHosts parses an OpenSSH config file (defaults to ~/.ssh/config when path is empty)
// and returns concrete named Host entries with HostName, Port, User, IdentityFile, and ProxyJump.
func (s *Service) DiscoverSSHConfigHosts(configPath string) ([]types.SSHConfigHost, error) {
	p := strings.TrimSpace(configPath)
	if p == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return []types.SSHConfigHost{}, nil
		}
		p = filepath.Join(home, ".ssh", "config")
	}
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return []types.SSHConfigHost{}, nil
		}
		return nil, fmt.Errorf("open ssh config %q: %w", p, err)
	}
	defer f.Close()

	return ParseSSHConfig(f), nil
}

// ParseSSHConfig extracts concrete Host definitions from an OpenSSH config reader.
func ParseSSHConfig(r io.Reader) []types.SSHConfigHost {
	scanner := bufio.NewScanner(r)
	var (
		out     []types.SSHConfigHost
		current []int // indices into out for active Host block
	)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Split key and value (whitespace or '=')
		var key, val string
		if idx := strings.IndexAny(line, " \t="); idx >= 0 {
			key = strings.ToLower(strings.TrimSpace(line[:idx]))
			val = strings.TrimSpace(strings.TrimLeft(line[idx+1:], "= \t"))
		} else {
			continue
		}
		if key == "host" {
			current = current[:0]
			for _, alias := range strings.Fields(val) {
				if strings.ContainsAny(alias, "*?!") {
					continue
				}
				out = append(out, types.SSHConfigHost{
					Alias:    alias,
					HostName: alias,
					Port:     22,
				})
				current = append(current, len(out)-1)
			}
			continue
		}
		if len(current) == 0 {
			continue
		}
		for _, idx := range current {
			switch key {
			case "hostname":
				out[idx].HostName = val
			case "port":
				if port, err := strconv.Atoi(val); err == nil && port > 0 {
					out[idx].Port = port
				}
			case "user":
				out[idx].User = val
			case "identityfile":
				out[idx].IdentityFile = strings.Trim(val, "\"")
			case "proxyjump":
				out[idx].ProxyJump = val
			}
		}
	}
	return out
}

// MARK: - Third-Party Connection Importer (DBeaver data-sources.json & Navicat .ncx)

// ImportExternalProfiles imports connection profiles from DBeaver JSON or Navicat NCX XML.
func (s *Service) ImportExternalProfiles(ctx context.Context, rawContent, formatHint string) (*types.ExternalImportResult, error) {
	trimmed := strings.TrimSpace(rawContent)
	if trimmed == "" {
		return nil, fmt.Errorf("import file content is empty")
	}

	fmtKind := strings.ToLower(strings.TrimSpace(formatHint))
	if fmtKind == "" || fmtKind == "auto" {
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			fmtKind = "dbeaver"
		} else if strings.HasPrefix(trimmed, "<") {
			fmtKind = "navicat"
		} else {
			return nil, fmt.Errorf("could not detect import format (expected DBeaver JSON or Navicat XML)")
		}
	}

	var (
		parsed   []types.ConnectionConfig
		warnings []string
		err      error
	)
	switch fmtKind {
	case "dbeaver":
		parsed, warnings, err = parseDBeaverJSON(trimmed)
	case "navicat":
		parsed, warnings, err = parseNavicatNCX(trimmed)
	default:
		return nil, fmt.Errorf("unsupported external import format %q (supported: dbeaver, navicat)", fmtKind)
	}
	if err != nil {
		return nil, err
	}

	saved := make([]types.ConnectionConfig, 0, len(parsed))
	for _, cfg := range parsed {
		cfg.ID = "" // allocate fresh Tawon connection ID
		res, err := s.SaveConnection(ctx, cfg)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %q: %v", cfg.Name, err))
			continue
		}
		saved = append(saved, res)
	}

	return &types.ExternalImportResult{
		Format:      fmtKind,
		Imported:    len(saved),
		Connections: saved,
		Warnings:    warnings,
	}, nil
}

func parseDBeaverJSON(raw string) ([]types.ConnectionConfig, []string, error) {
	type dbeaverConfig struct {
		Host     string `json:"host"`
		Port     any    `json:"port"`
		Database string `json:"database"`
		URL      string `json:"url"`
		User     string `json:"user"`
	}
	type dbeaverConn struct {
		Provider      string        `json:"provider"`
		Driver        string        `json:"driver"`
		Name          string        `json:"name"`
		Folder        string        `json:"folder"`
		ReadOnly      bool          `json:"read-only"`
		Configuration dbeaverConfig `json:"configuration"`
	}
	type dbeaverFile struct {
		Connections map[string]dbeaverConn `json:"connections"`
	}

	var doc dbeaverFile
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, nil, fmt.Errorf("parse DBeaver JSON: %w", err)
	}

	var (
		out      []types.ConnectionConfig
		warnings []string
	)
	for id, c := range doc.Connections {
		eng := mapExternalEngineKind(c.Provider)
		if eng == "" {
			eng = mapExternalEngineKind(c.Driver)
		}
		if eng == "" {
			warnings = append(warnings, fmt.Sprintf("unsupported provider/driver %q/%q for %q", c.Provider, c.Driver, c.Name))
			continue
		}
		spec, _ := manifest.Lookup(eng)
		port := spec.DefaultPort
		switch pv := c.Configuration.Port.(type) {
		case float64:
			if int(pv) > 0 {
				port = int(pv)
			}
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(pv)); err == nil && n > 0 {
				port = n
			}
		}

		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = id
		}
		cfg := types.ConnectionConfig{
			Name:        name,
			Engine:      eng,
			Host:        strings.TrimSpace(c.Configuration.Host),
			Port:        port,
			Database:    strings.TrimSpace(c.Configuration.Database),
			Username:    strings.TrimSpace(c.Configuration.User),
			Folder:      strings.TrimSpace(c.Folder),
			ReadOnly:    c.ReadOnly,
			Environment: types.EnvDevelopment,
		}
		if eng == types.EngineSQLite {
			cfg.FilePath = cfg.Database
			cfg.Database = "main"
		} else if cfg.Host == "" {
			cfg.Host = "127.0.0.1"
		}
		out = append(out, cfg)
	}
	return out, warnings, nil
}

func parseNavicatNCX(raw string) ([]types.ConnectionConfig, []string, error) {
	type ncxConn struct {
		ConnectionName string `xml:"ConnectionName,attr"`
		ConnType       string `xml:"ConnType,attr"`
		Host           string `xml:"Host,attr"`
		Port           string `xml:"Port,attr"`
		Database       string `xml:"Database,attr"`
		DatabaseFile   string `xml:"DatabaseFileName,attr"`
		UserName       string `xml:"UserName,attr"`
		SSH            string `xml:"SSH,attr"`
		SSHHost        string `xml:"SSH_Host,attr"`
		SSHPort        string `xml:"SSH_Port,attr"`
		SSHUserName    string `xml:"SSH_UserName,attr"`
		SSL            string `xml:"SSL,attr"`
	}
	type ncxDoc struct {
		Connections []ncxConn `xml:"Connection"`
	}

	var doc ncxDoc
	if err := xml.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, nil, fmt.Errorf("parse Navicat NCX XML: %w", err)
	}

	var (
		out      []types.ConnectionConfig
		warnings []string
	)
	for _, c := range doc.Connections {
		eng := mapExternalEngineKind(c.ConnType)
		if eng == "" {
			warnings = append(warnings, fmt.Sprintf("unsupported Navicat ConnType %q for %q", c.ConnType, c.ConnectionName))
			continue
		}
		spec, _ := manifest.Lookup(eng)
		port := spec.DefaultPort
		if n, err := strconv.Atoi(strings.TrimSpace(c.Port)); err == nil && n > 0 {
			port = n
		}
		cfg := types.ConnectionConfig{
			Name:        strings.TrimSpace(c.ConnectionName),
			Engine:      eng,
			Host:        strings.TrimSpace(c.Host),
			Port:        port,
			Database:    strings.TrimSpace(c.Database),
			Username:    strings.TrimSpace(c.UserName),
			Environment: types.EnvDevelopment,
		}
		if cfg.Name == "" {
			cfg.Name = fmt.Sprintf("%s (%s)", spec.Label, cfg.Host)
		}
		if eng == types.EngineSQLite {
			cfg.FilePath = strings.TrimSpace(c.DatabaseFile)
			if cfg.FilePath == "" {
				cfg.FilePath = cfg.Database
			}
			cfg.Database = "main"
		}
		if strings.EqualFold(c.SSL, "true") || c.SSL == "1" {
			cfg.TLS = &types.TLSConfig{Enabled: true}
		}
		if (strings.EqualFold(c.SSH, "true") || c.SSH == "1") && strings.TrimSpace(c.SSHHost) != "" {
			sshPort := 22
			if sp, err := strconv.Atoi(strings.TrimSpace(c.SSHPort)); err == nil && sp > 0 {
				sshPort = sp
			}
			cfg.SSH = &types.SSHConfig{
				Enabled:  true,
				Host:     strings.TrimSpace(c.SSHHost),
				Port:     sshPort,
				Username: strings.TrimSpace(c.SSHUserName),
			}
		}
		out = append(out, cfg)
	}
	return out, warnings, nil
}

func mapExternalEngineKind(raw string) types.EngineKind {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "cockroach"):
		return types.EngineCockroachDB
	case strings.Contains(s, "redshift"):
		return types.EngineRedshift
	case strings.Contains(s, "questdb"):
		return types.EngineQuestDB
	case strings.Contains(s, "tidb"):
		return types.EngineTiDB
	case strings.Contains(s, "starrocks") || strings.Contains(s, "doris"):
		return types.EngineStarRocks
	case strings.Contains(s, "dolt"):
		return types.EngineDolt
	case strings.Contains(s, "trino") || strings.Contains(s, "presto"):
		return types.EngineTrino
	case strings.Contains(s, "libsql") || strings.Contains(s, "turso"):
		return types.EngineLibSQL
	case strings.Contains(s, "cloudflare") || s == "d1":
		return types.EngineD1
	case strings.Contains(s, "meilisearch"):
		return types.EngineMeilisearch
	case strings.Contains(s, "qdrant"):
		return types.EngineQdrant
	case strings.Contains(s, "influx"):
		return types.EngineInfluxDB
	case strings.Contains(s, "couchdb"):
		return types.EngineCouchDB
	case strings.Contains(s, "postgres") || s == "pgsql" || s == "pg":
		return types.EnginePostgres
	case strings.Contains(s, "mysql") || strings.Contains(s, "mariadb"):
		return types.EngineMySQL
	case strings.Contains(s, "sqlite"):
		return types.EngineSQLite
	case strings.Contains(s, "mssql") || strings.Contains(s, "sqlserver"):
		return types.EngineSQLServer
	case strings.Contains(s, "clickhouse"):
		return types.EngineClickHouse
	case strings.Contains(s, "oracle"):
		return types.EngineOracle
	case strings.Contains(s, "mongo"):
		return types.EngineMongoDB
	case strings.Contains(s, "redis") || strings.Contains(s, "valkey"):
		return types.EngineRedis
	case strings.Contains(s, "elastic"):
		return types.EngineElasticsearch
	default:
		return ""
	}
}

// MARK: - AES-256-GCM Encrypted Workspace Vault (.tawonvault)

type vaultEnvelope struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Cipher     string `json:"cipher"`
	SaltB64    string `json:"salt"`
	NonceB64   string `json:"nonce"`
	PayloadB64 string `json:"payload"`
	ExportedAt string `json:"exportedAt"`
}

type vaultPlaintext struct {
	Connections []types.ConnectionConfig `json:"connections"`
	Snippets    []types.SavedQuery       `json:"snippets"`
	Settings    types.WorkspaceSettings  `json:"settings"`
}

// ExportEncryptedVault encrypts connections, saved SQL snippets, and workspace preferences
// into a portable AES-256-GCM + scrypt JSON bundle.
func (s *Service) ExportEncryptedVault(ctx context.Context, passphrase string) (string, error) {
	if len(passphrase) < 6 {
		return "", fmt.Errorf("vault passphrase must be at least 6 characters")
	}
	conns, err := s.ListConnections(ctx)
	if err != nil {
		return "", err
	}
	snippets, err := s.ListSavedQueries(ctx)
	if err != nil {
		return "", err
	}
	settings, err := s.GetWorkspaceSettings(ctx)
	if err != nil {
		settings = types.DefaultWorkspaceSettings()
	}

	plainBytes, err := json.Marshal(vaultPlaintext{
		Connections: conns,
		Snippets:    snippets,
		Settings:    settings,
	})
	if err != nil {
		return "", fmt.Errorf("marshal vault payload: %w", err)
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate vault salt: %w", err)
	}
	key, err := scrypt.Key([]byte(passphrase), salt, 32768, 8, 1, 32)
	if err != nil {
		return "", fmt.Errorf("derive vault key: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("init aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("init gcm: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nil, nonce, plainBytes, []byte("tawon-vault-v1"))
	env := vaultEnvelope{
		Format:     "tawon-vault",
		Version:    1,
		KDF:        "scrypt-32768-8-1",
		Cipher:     "aes-256-gcm",
		SaltB64:    base64.StdEncoding.EncodeToString(salt),
		NonceB64:   base64.StdEncoding.EncodeToString(nonce),
		PayloadB64: base64.StdEncoding.EncodeToString(ciphertext),
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ImportEncryptedVault decrypts and restores connections, saved snippets, and workspace preferences.
func (s *Service) ImportEncryptedVault(ctx context.Context, vaultJSON, passphrase string) (*types.VaultImportResult, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, fmt.Errorf("passphrase is required to decrypt vault")
	}
	var env vaultEnvelope
	if err := json.Unmarshal([]byte(vaultJSON), &env); err != nil {
		return nil, fmt.Errorf("invalid vault JSON: %w", err)
	}
	if env.Format != "tawon-vault" || env.Version != 1 {
		return nil, fmt.Errorf("unsupported vault format %q (version %d)", env.Format, env.Version)
	}
	salt, err := base64.StdEncoding.DecodeString(env.SaltB64)
	if err != nil {
		return nil, fmt.Errorf("decode vault salt: %w", err)
	}
	nonce, err := base64.StdEncoding.DecodeString(env.NonceB64)
	if err != nil {
		return nil, fmt.Errorf("decode vault nonce: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.PayloadB64)
	if err != nil {
		return nil, fmt.Errorf("decode vault payload: %w", err)
	}

	key, err := scrypt.Key([]byte(passphrase), salt, 32768, 8, 1, 32)
	if err != nil {
		return nil, fmt.Errorf("derive vault key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}
	plainBytes, err := gcm.Open(nil, nonce, ciphertext, []byte("tawon-vault-v1"))
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt vault (wrong passphrase or corrupted file)")
	}

	var data vaultPlaintext
	if err := json.Unmarshal(plainBytes, &data); err != nil {
		return nil, fmt.Errorf("decode vault contents: %w", err)
	}

	res := &types.VaultImportResult{}
	for _, c := range data.Connections {
		if _, err := s.SaveConnection(ctx, c); err == nil {
			res.ConnectionsImported++
		}
	}
	for _, q := range data.Snippets {
		if _, err := s.SaveQuery(ctx, q); err == nil {
			res.SnippetsImported++
		}
	}
	if data.Settings.EditorFontSize > 0 {
		if _, err := s.SaveWorkspaceSettings(ctx, data.Settings); err == nil {
			res.SettingsRestored = true
		}
	}
	return res, nil
}

// MARK: - Redis Interactive Command Console & MongoDB Aggregation Pipeline

var redisWriteCommands = map[string]struct{}{
	"SET": {}, "SETEX": {}, "PSETEX": {}, "SETNX": {}, "MSET": {}, "DEL": {}, "UNLINK": {},
	"EXPIRE": {}, "PEXPIRE": {}, "PERSIST": {}, "RENAME": {}, "INCR": {}, "DECR": {}, "INCRBY": {},
	"HSET": {}, "HDEL": {}, "LPUSH": {}, "RPUSH": {}, "LPOP": {}, "RPOP": {}, "LSET": {},
	"SADD": {}, "SREM": {}, "ZADD": {}, "ZREM": {}, "XADD": {}, "XDEL": {},
	"FLUSHDB": {}, "FLUSHALL": {}, "SHUTDOWN": {}, "SAVE": {}, "BGSAVE": {}, "CONFIG": {},
}

// RedisRunCommand runs an interactive Redis command with read-only connection protection.
func (s *Service) RedisRunCommand(ctx context.Context, connectionID, commandLine string) (*types.RedisCommandResult, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(strings.TrimSpace(commandLine))
	if len(fields) == 0 {
		return nil, fmt.Errorf("redis command is required")
	}
	cmdUpper := strings.ToUpper(fields[0])
	if ac.cfg.ReadOnly {
		if _, isWrite := redisWriteCommands[cmdUpper]; isWrite {
			// Allow CONFIG GET in read-only mode.
			if !(cmdUpper == "CONFIG" && len(fields) >= 2 && strings.EqualFold(fields[1], "GET")) {
				return nil, fmt.Errorf("%w: Redis command %q is blocked on read-only connection %q", ErrGuardBlocked, cmdUpper, ac.cfg.Name)
			}
		}
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return nil, fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.RunCommand(ctx, commandLine)
}

// MongoAggregate executes a MongoDB aggregation pipeline JSON array with read-only guard on $out / $merge.
func (s *Service) MongoAggregate(ctx context.Context, connectionID, database, collection, pipelineJSON string, limit int64) ([]types.MongoDocument, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly {
		lower := strings.ToLower(pipelineJSON)
		if strings.Contains(lower, "\"$out\"") || strings.Contains(lower, "\"$merge\"") {
			return nil, fmt.Errorf("%w: aggregation stages $out/$merge are blocked on read-only connection %q", ErrGuardBlocked, ac.cfg.Name)
		}
	}
	ms, ok := ac.session.(driver.MongoSession)
	if !ok {
		return nil, fmt.Errorf("connection %q is not a MongoDB session", ac.cfg.Name)
	}
	return ms.AggregateDocuments(ctx, database, collection, pipelineJSON, limit)
}
