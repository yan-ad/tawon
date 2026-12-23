// Package builtin wires every database driver that ships with Tawon.
package builtin

import (
	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/clickhouse"
	"github.com/tawon-app/tawon/engine/internal/driver/couchdb"
	"github.com/tawon-app/tawon/engine/internal/driver/d1"
	"github.com/tawon-app/tawon/engine/internal/driver/elasticsearch"
	"github.com/tawon-app/tawon/engine/internal/driver/influxdb"
	"github.com/tawon-app/tawon/engine/internal/driver/libsql"
	"github.com/tawon-app/tawon/engine/internal/driver/meilisearch"
	"github.com/tawon-app/tawon/engine/internal/driver/mongodb"
	"github.com/tawon-app/tawon/engine/internal/driver/mysql"
	"github.com/tawon-app/tawon/engine/internal/driver/oracle"
	"github.com/tawon-app/tawon/engine/internal/driver/postgres"
	"github.com/tawon-app/tawon/engine/internal/driver/qdrant"
	"github.com/tawon-app/tawon/engine/internal/driver/redis"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlite"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlserver"
	"github.com/tawon-app/tawon/engine/internal/driver/trino"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// RegisterAll adds a driver to reg for every engine in the manifest.
func RegisterAll(reg *driver.Registry) {
	// Core relational & analytical SQL
	reg.Register(sqlite.New())
	reg.Register(postgres.New())
	reg.Register(mysql.New())
	reg.Register(sqlserver.New())
	reg.Register(clickhouse.New())
	reg.Register(oracle.New())

	// Wire-compatible distributed, cloud & versioned SQL
	reg.Register(postgres.NewForKind(types.EngineCockroachDB))
	reg.Register(postgres.NewForKind(types.EngineRedshift))
	reg.Register(postgres.NewForKind(types.EngineQuestDB))
	reg.Register(mysql.NewForKind(types.EngineTiDB))
	reg.Register(mysql.NewForKind(types.EngineStarRocks))
	reg.Register(mysql.NewForKind(types.EngineDolt))

	// HTTP / Edge / OLAP SQL
	reg.Register(trino.New())
	reg.Register(libsql.New())
	reg.Register(d1.New())

	// Search, Vector, Time-Series, Document & Key-Value
	reg.Register(elasticsearch.New())
	reg.Register(redis.New())
	reg.Register(mongodb.New())
	reg.Register(meilisearch.New())
	reg.Register(qdrant.New())
	reg.Register(influxdb.New())
	reg.Register(couchdb.New())
}
