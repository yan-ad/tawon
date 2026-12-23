package manifest

import "github.com/tawon-app/tawon/engine/internal/types"

// Capabilities declares what operations an engine natively supports.
type Capabilities struct {
	SQL                  bool `json:"sql"`
	Schemas              bool `json:"schemas"`
	Transactions         bool `json:"transactions"`
	InlineEdit           bool `json:"inlineEdit"`
	ExplainPlan          bool `json:"explainPlan"`
	DDL                  bool `json:"ddl"`
	FileBased            bool `json:"fileBased"`
	KeyValueBrowser      bool `json:"keyValueBrowser"`
	DocumentBrowser      bool `json:"documentBrowser"`
	TransactionalDDL     bool `json:"transactionalDdl"`
	SupportsSSHTunnel    bool `json:"supportsSshTunnel"`
	SupportsTLS          bool `json:"supportsTls"`
	RequiresDatabaseName bool `json:"requiresDatabaseName"`
}

// EngineSpec defines static metadata and defaults for a database engine.
type EngineSpec struct {
	Kind          types.EngineKind `json:"kind"`
	Label         string           `json:"label"`
	Category      string           `json:"category"` // "relational" | "analytical" | "key-value" | "document" | "search" | "vector" | "time-series"
	DefaultPort   int              `json:"defaultPort"`
	DefaultUser   string           `json:"defaultUser,omitempty"`
	DefaultDB     string           `json:"defaultDatabase,omitempty"`
	QueryLanguage string           `json:"queryLanguage"` // "sql" | "redis" | "mongodb" | "json" | "flux"
	AccentHex     string           `json:"accentHex"`
	Capabilities  Capabilities     `json:"capabilities"`
}

var specs = []EngineSpec{
	{
		Kind:          types.EnginePostgres,
		Label:         "PostgreSQL",
		Category:      "relational",
		DefaultPort:   5432,
		DefaultUser:   "postgres",
		DefaultDB:     "postgres",
		QueryLanguage: "sql",
		AccentHex:     "#336791",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           true,
			Transactions:      true,
			InlineEdit:        true,
			ExplainPlan:       true,
			DDL:               true,
			TransactionalDDL:  true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineMySQL,
		Label:         "MySQL / MariaDB",
		Category:      "relational",
		DefaultPort:   3306,
		DefaultUser:   "root",
		QueryLanguage: "sql",
		AccentHex:     "#00758F",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           false,
			Transactions:      true,
			InlineEdit:        true,
			ExplainPlan:       true,
			DDL:               true,
			TransactionalDDL:  false,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineSQLite,
		Label:         "SQLite",
		Category:      "relational",
		DefaultPort:   0,
		QueryLanguage: "sql",
		AccentHex:     "#0F80CC",
		Capabilities: Capabilities{
			SQL:              true,
			Schemas:          false,
			Transactions:     true,
			InlineEdit:       true,
			ExplainPlan:      true,
			DDL:              true,
			FileBased:        true,
			TransactionalDDL: true,
		},
	},
	{
		Kind:          types.EngineSQLServer,
		Label:         "SQL Server",
		Category:      "relational",
		DefaultPort:   1433,
		DefaultUser:   "sa",
		DefaultDB:     "master",
		QueryLanguage: "sql",
		AccentHex:     "#CC2927",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           true,
			Transactions:      true,
			InlineEdit:        true,
			ExplainPlan:       true,
			DDL:               true,
			TransactionalDDL:  true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineClickHouse,
		Label:         "ClickHouse",
		Category:      "analytical",
		DefaultPort:   9000,
		DefaultUser:   "default",
		DefaultDB:     "default",
		QueryLanguage: "sql",
		AccentHex:     "#FFCC01",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           false,
			Transactions:      false,
			InlineEdit:        false,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineOracle,
		Label:         "Oracle",
		Category:      "relational",
		DefaultPort:   1521,
		DefaultUser:   "system",
		DefaultDB:     "XE",
		QueryLanguage: "sql",
		AccentHex:     "#F80000",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           true,
			Transactions:      true,
			InlineEdit:        true,
			ExplainPlan:       true,
			DDL:               true,
			TransactionalDDL:  false,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineElasticsearch,
		Label:         "Elasticsearch / OpenSearch",
		Category:      "document",
		DefaultPort:   9200,
		DefaultUser:   "elastic",
		QueryLanguage: "json",
		AccentHex:     "#00BFB3",
		Capabilities: Capabilities{
			DocumentBrowser:   true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineRedis,
		Label:         "Redis / Valkey",
		Category:      "key-value",
		DefaultPort:   6379,
		DefaultDB:     "0",
		QueryLanguage: "redis",
		AccentHex:     "#DC382D",
		Capabilities: Capabilities{
			KeyValueBrowser:   true,
			InlineEdit:        true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineMongoDB,
		Label:         "MongoDB",
		Category:      "document",
		DefaultPort:   27017,
		DefaultDB:     "admin",
		QueryLanguage: "mongodb",
		AccentHex:     "#47A248",
		Capabilities: Capabilities{
			DocumentBrowser:   true,
			InlineEdit:        true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineCockroachDB,
		Label:         "CockroachDB",
		Category:      "relational",
		DefaultPort:   26257,
		DefaultUser:   "root",
		DefaultDB:     "defaultdb",
		QueryLanguage: "sql",
		AccentHex:     "#6933FF",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           true,
			Transactions:      true,
			InlineEdit:        true,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineRedshift,
		Label:         "Amazon Redshift",
		Category:      "analytical",
		DefaultPort:   5439,
		DefaultUser:   "awsuser",
		DefaultDB:     "dev",
		QueryLanguage: "sql",
		AccentHex:     "#8C4FFF",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           true,
			Transactions:      true,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineQuestDB,
		Label:         "QuestDB",
		Category:      "time-series",
		DefaultPort:   8812,
		DefaultUser:   "admin",
		DefaultDB:     "qdb",
		QueryLanguage: "sql",
		AccentHex:     "#D14671",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           false,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineTiDB,
		Label:         "TiDB",
		Category:      "relational",
		DefaultPort:   4000,
		DefaultUser:   "root",
		QueryLanguage: "sql",
		AccentHex:     "#E30C34",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           false,
			Transactions:      true,
			InlineEdit:        true,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineStarRocks,
		Label:         "StarRocks / Doris",
		Category:      "analytical",
		DefaultPort:   9030,
		DefaultUser:   "root",
		QueryLanguage: "sql",
		AccentHex:     "#19A3FF",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           false,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineDolt,
		Label:         "Dolt (Versioned SQL)",
		Category:      "relational",
		DefaultPort:   3306,
		DefaultUser:   "root",
		QueryLanguage: "sql",
		AccentHex:     "#3F66FF",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           false,
			Transactions:      true,
			InlineEdit:        true,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineTrino,
		Label:         "Trino / Presto",
		Category:      "analytical",
		DefaultPort:   8080,
		DefaultUser:   "trino",
		QueryLanguage: "sql",
		AccentHex:     "#DD00A1",
		Capabilities: Capabilities{
			SQL:               true,
			Schemas:           true,
			ExplainPlan:       true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineLibSQL,
		Label:         "Turso / libSQL",
		Category:      "relational",
		DefaultPort:   8080,
		DefaultDB:     "main",
		QueryLanguage: "sql",
		AccentHex:     "#4FF8D2",
		Capabilities: Capabilities{
			SQL:               true,
			InlineEdit:        true,
			DDL:               true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineD1,
		Label:         "Cloudflare D1",
		Category:      "relational",
		DefaultPort:   443,
		QueryLanguage: "sql",
		AccentHex:     "#F38020",
		Capabilities: Capabilities{
			SQL:         true,
			InlineEdit:  true,
			DDL:         true,
			SupportsTLS: true,
		},
	},
	{
		Kind:          types.EngineMeilisearch,
		Label:         "Meilisearch",
		Category:      "search",
		DefaultPort:   7700,
		QueryLanguage: "json",
		AccentHex:     "#FF5CAA",
		Capabilities: Capabilities{
			DocumentBrowser:   true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineQdrant,
		Label:         "Qdrant Vector DB",
		Category:      "vector",
		DefaultPort:   6333,
		QueryLanguage: "json",
		AccentHex:     "#DC244C",
		Capabilities: Capabilities{
			DocumentBrowser:   true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineInfluxDB,
		Label:         "InfluxDB",
		Category:      "time-series",
		DefaultPort:   8086,
		QueryLanguage: "flux",
		AccentHex:     "#22ADF6",
		Capabilities: Capabilities{
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
	{
		Kind:          types.EngineCouchDB,
		Label:         "Apache CouchDB",
		Category:      "document",
		DefaultPort:   5984,
		DefaultUser:   "admin",
		QueryLanguage: "json",
		AccentHex:     "#E42528",
		Capabilities: Capabilities{
			DocumentBrowser:   true,
			SupportsSSHTunnel: true,
			SupportsTLS:       true,
		},
	},
}

// All returns a copy of all registered engine specifications.
func All() []EngineSpec {
	out := make([]EngineSpec, len(specs))
	copy(out, specs)
	return out
}

// Lookup returns the EngineSpec for a given EngineKind.
func Lookup(kind types.EngineKind) (EngineSpec, bool) {
	for _, s := range specs {
		if s.Kind == kind {
			return s, true
		}
	}
	return EngineSpec{}, false
}
