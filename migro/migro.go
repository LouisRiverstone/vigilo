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
	"github.com/LouisRiverstone/migro/migrate"
	"github.com/LouisRiverstone/migro/orm"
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

// PruneModels schedules model:prune: it prunes every model registered with orm.RegisterPrunable.
// Chain the frequency on the result: PruneModels(s, db).Daily().
func PruneModels(s *vigilo.Schedule, db *migrodb.DB) *vigilo.Event {
	return s.Call(func(ctx context.Context) error {
		_, err := orm.PruneAll(ctx, db)
		return err
	}).Named("migro:model-prune")
}

// PendingMigrations schedules migrate:status as a check: when the migrator has migrations not yet
// applied, onPending receives their names, so a deploy that forgot `migrate` raises an alert.
func PendingMigrations(s *vigilo.Schedule, m *migrate.Migrator, onPending func(ctx context.Context, names []string) error) *vigilo.Event {
	return s.Call(func(ctx context.Context) error {
		rows, err := m.Status(ctx)
		if err != nil {
			return err
		}
		var names []string
		for _, r := range rows {
			if !r.Applied {
				names = append(names, r.Name)
			}
		}
		if len(names) == 0 {
			return nil
		}
		return onPending(ctx, names)
	}).Named("migro:pending-migrations")
}
