package migro_test

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	migrodb "github.com/LouisRiverstone/migro"
	_ "github.com/LouisRiverstone/migro/dialect/sqlite"
	"github.com/LouisRiverstone/migro/migrate"
	"github.com/LouisRiverstone/migro/orm"
	"github.com/LouisRiverstone/migro/schema"
	"github.com/LouisRiverstone/vigilo"
	vigilomigro "github.com/LouisRiverstone/vigilo/migro"
)

var ctx = context.Background()

func open(t *testing.T) *migrodb.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "vigilo.db") + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)"
	db, err := migrodb.Open(migrodb.Config{Dialect: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	if err := vigilomigro.CreateCacheTable(ctx, schema.New(db), ""); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestCacheLocksInTheDatabase(t *testing.T) {
	db := open(t)
	c, err := vigilomigro.Cache(db, "")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Add(ctx, "k", "a", time.Minute); err != nil || !ok {
		t.Fatalf("first Add: %v %v", ok, err)
	}
	if ok, _ := c.Add(ctx, "k", "b", time.Minute); ok {
		t.Fatal("second Add must lose")
	}
	if ok, _ := c.ForgetIf(ctx, "k", "b"); ok {
		t.Fatal("only the owner releases")
	}
	if ok, _ := c.ForgetIf(ctx, "k", "a"); !ok {
		t.Fatal("owner releases")
	}
	if ok, _ := c.Add(ctx, "k", "c", 0); !ok {
		t.Fatal("a released key is free")
	}
}

// Two schedulers on one database: the task runs once, which is what OnOneServer promises.
func TestOnOneServerAcrossSchedulersSharingTheDatabase(t *testing.T) {
	db := open(t)
	var ran atomic.Int32
	now := time.Date(2026, 3, 3, 13, 0, 0, 0, time.UTC)
	for range 2 {
		cache, err := vigilomigro.Cache(db, "")
		if err != nil {
			t.Fatal(err)
		}
		s, _ := vigilo.New(vigilo.Config{Cache: cache, Now: func() time.Time { return now }})
		s.Call(func(context.Context) error { ran.Add(1); return nil }).Named("report").OnOneServer().WithoutOverlapping()
		if _, err := s.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if ran.Load() != 1 {
		t.Fatalf("ran %d times", ran.Load())
	}
}

func TestNilDatabaseIsAnError(t *testing.T) {
	if _, err := vigilomigro.Cache(nil, ""); vigilo.CodeOf(err) != vigilo.InvalidConfig {
		t.Fatalf("%v", err)
	}
}

type staleSession struct {
	orm.BaseModel
	Name      string
	ExpiresAt time.Time
}

func (staleSession) TableName() string { return "stale_sessions" }
func (staleSession) Prunable(q *orm.Query[staleSession]) *orm.Query[staleSession] {
	return q.Where("expires_at < ?", time.Now())
}

func TestPruneModelsDeletesWhatTheModelSaysIsStale(t *testing.T) {
	db := open(t)
	if err := db.Gorm.AutoMigrate(&staleSession{}); err != nil {
		t.Fatal(err)
	}
	sessions := orm.New[staleSession](db)
	for _, e := range []time.Time{time.Now().Add(-time.Hour), time.Now().Add(time.Hour)} {
		if err := sessions.Create(ctx, &staleSession{Name: "s", ExpiresAt: e}); err != nil {
			t.Fatal(err)
		}
	}
	orm.RegisterPrunable[staleSession]("stale_sessions")
	s, _ := vigilo.New(vigilo.Config{})
	vigilomigro.PruneModels(s, db).Daily()
	res, err := s.Test(ctx, "migro:model-prune")
	if err != nil || res.Err != nil {
		t.Fatalf("%v %v", err, res.Err)
	}
	if n, _ := sessions.Query().Count(ctx); n != 1 {
		t.Fatalf("one live session must stay, got %d", n)
	}
}

func TestPendingMigrationsReportsOnlyTheUnapplied(t *testing.T) {
	db := open(t)
	noop := func(context.Context, *schema.Builder) error { return nil }
	m := migrate.New(db)
	if err := m.Add(migrate.Migration{Name: "001_a", Up: noop}, migrate.Migration{Name: "002_b", Up: noop}); err != nil {
		t.Fatal(err)
	}
	var got []string
	s, _ := vigilo.New(vigilo.Config{})
	vigilomigro.PendingMigrations(s, m, func(_ context.Context, names []string) error { got = names; return nil }).Daily()
	if _, err := s.Test(ctx, "migro:pending-migrations"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("both are pending: %v", got)
	}
	if _, err := m.Run(ctx, migrate.RunOptions{}); err != nil {
		t.Fatal(err)
	}
	got = nil
	if _, err := s.Test(ctx, "migro:pending-migrations"); err != nil || got != nil {
		t.Fatalf("nothing pending: %v %v", err, got)
	}
}
