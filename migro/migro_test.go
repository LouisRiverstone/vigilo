package migro_test

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	migrodb "github.com/LouisRiverstone/migro"
	_ "github.com/LouisRiverstone/migro/dialect/sqlite"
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
