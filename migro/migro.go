// Package migro connects vigilo to migro (github.com/LouisRiverstone/migro). vigilo itself never
// needs migro; this module is for applications that already use it and want OnOneServer and
// WithoutOverlapping locks in their database, with no Redis:
//
//	import vigilomigro "github.com/LouisRiverstone/vigilo/migro"
//
//	db, _ := migro.Open(migro.Config{Dialect: "postgres", DSN: dsn})
//	cache, _ := vigilomigro.Cache(db, "")
//	s, _ := vigilo.New(vigilo.Config{Cache: cache})
//
// The cache table is the same one perago uses (`cache`: key, value, expiration), so an app that
// runs both shares one table. CreateCacheTable is the migro migration for it.
package migro

import (
	"context"

	migrodb "github.com/LouisRiverstone/migro"
	"github.com/LouisRiverstone/migro/schema"
	peragodb "github.com/LouisRiverstone/perago/database"
	peragomigro "github.com/LouisRiverstone/perago/migro"
	"github.com/LouisRiverstone/vigilo"
)

// TableName is the default cache table.
const TableName = peragodb.CacheTable

// Cache returns a vigilo.Cache stored in db's cache table ("" is TableName), atomic on every
// migro dialect. Pass db.Transaction's handle to lock inside a transaction.
func Cache(db *migrodb.DB, table string) (vigilo.Cache, error) {
	conn, err := peragomigro.Connect(db)
	if err != nil {
		return nil, vigilo.Wrap(vigilo.InvalidConfig, err, "connecting the cache to migro")
	}
	return peragodb.NewCache(conn, table), nil
}

// CreateCacheTable creates the cache table (key, value, expiration); call it from a migro
// migration's Up. name "" keeps TableName.
func CreateCacheTable(ctx context.Context, s *schema.Builder, name string) error {
	return peragomigro.CreateCacheTable(ctx, s, name)
}
