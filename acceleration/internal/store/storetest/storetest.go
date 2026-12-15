//go:build integration

// Package storetest provisions fast, pre-migrated test databases by cloning a shared
// Postgres template database instead of running the full migration history per suite or test.
package storetest

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv"
)

func allTemplate(ctx context.Context, baseDSN string, dirtyTracked bool) (string, error) {
	suffix := "tpl_all_" + store.MigrationHash()
	if dirtyTracked {
		suffix = "tpl_alld2_" + store.MigrationHash()
	}
	return testenv.EnsureTemplate(ctx, baseDSN, suffix, func(tplDSN string) error {
		db, err := store.OpenShards(store.Options{DSN: tplDSN, MaxOpenConns: 2, MaxLockConns: 1})
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Migrate(ctx); err != nil {
			return err
		}
		if dirtyTracked {
			return testenv.EnableDirtyTracking(ctx, db.GlobalDB().DB)
		}
		return nil
	})
}

func shardTemplate(ctx context.Context, baseDSN string, dirtyTracked bool) (string, error) {
	sSuffix := "tpl_s_" + store.MigrationHash()
	if dirtyTracked {
		sSuffix = "tpl_sd2_" + store.MigrationHash()
	}
	return testenv.EnsureTemplate(ctx, baseDSN, sSuffix, func(tplDSN string) error {
		db, err := store.OpenShards(store.Options{DSN: tplDSN, MaxOpenConns: 2, MaxLockConns: 1})
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.MigrateShard(ctx); err != nil {
			return err
		}
		if dirtyTracked {
			return testenv.EnableDirtyTracking(ctx, db.ShardDB().DB)
		}
		return nil
	})
}

func shardedTemplates(ctx context.Context, baseDSN string, dirtyTracked bool) (globalTpl, shardTpl string, err error) {
	gSuffix := "tpl_g_" + store.MigrationHash()
	if dirtyTracked {
		gSuffix = "tpl_gd2_" + store.MigrationHash()
	}
	globalTpl, err = testenv.EnsureTemplate(ctx, baseDSN, gSuffix, func(tplDSN string) error {
		db, err := store.OpenShards(store.Options{DSN: tplDSN, MaxOpenConns: 2, MaxLockConns: 1})
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.MigrateGlobal(ctx); err != nil {
			return err
		}
		if dirtyTracked {
			return testenv.EnableDirtyTracking(ctx, db.GlobalDB().DB)
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	shardTpl, err = shardTemplate(ctx, baseDSN, dirtyTracked)
	return globalTpl, shardTpl, err
}

// MigratedDatabase returns a database named after name, freshly cloned from the current
// pre-migrated template (dropping any prior database of that name so schema changes always
// apply on persistent local Postgres instances).
func MigratedDatabase(ctx context.Context, baseDSN, name string) (string, error) {
	tpl, err := allTemplate(ctx, baseDSN, false)
	if err != nil {
		return "", err
	}
	return testenv.CloneDatabase(ctx, baseDSN, name, tpl, true)
}

// MigratedShardDatabase returns a shard-only database named after name, freshly cloned from
// the current pre-migrated shard template.
func MigratedShardDatabase(ctx context.Context, baseDSN, name string) (string, error) {
	tpl, err := shardTemplate(ctx, baseDSN, false)
	if err != nil {
		return "", err
	}
	return testenv.CloneDatabase(ctx, baseDSN, name, tpl, true)
}

// FreshDatabase returns a freshly cloned, pre-migrated database named after name (dropping any
// prior database of that name).
func FreshDatabase(ctx context.Context, baseDSN, name string) (string, error) {
	tpl, err := allTemplate(ctx, baseDSN, false)
	if err != nil {
		return "", err
	}
	return testenv.CloneDatabase(ctx, baseDSN, name, tpl, true)
}

// DirtyTrackedDatabase returns a freshly cloned, pre-migrated database with dirty-table
// tracking enabled so Clean can empty only tables written by each test.
func DirtyTrackedDatabase(ctx context.Context, baseDSN, name string) (string, error) {
	tpl, err := allTemplate(ctx, baseDSN, true)
	if err != nil {
		return "", err
	}
	return testenv.CloneDatabase(ctx, baseDSN, name, tpl, true)
}

// FreshShardedDatabases returns freshly cloned, pre-migrated global and shard databases with
// dirty-table tracking enabled when dirtyTracked is true.
func FreshShardedDatabases(ctx context.Context, baseDSN, globalName string, shardNames []string, dirtyTracked bool) (globalDSN string, shardDSNs []string, err error) {
	gTpl, sTpl, err := shardedTemplates(ctx, baseDSN, dirtyTracked)
	if err != nil {
		return "", nil, err
	}
	globalDSN, err = testenv.CloneDatabase(ctx, baseDSN, globalName, gTpl, true)
	if err != nil {
		return "", nil, err
	}
	shardDSNs = make([]string, len(shardNames))
	for i, sName := range shardNames {
		shardDSNs[i], err = testenv.CloneDatabase(ctx, baseDSN, sName, sTpl, true)
		if err != nil {
			return "", nil, err
		}
	}
	return globalDSN, shardDSNs, nil
}

// Clean empties only the tables written since the previous Clean on a dirty-tracked store.
func Clean(ctx context.Context, s *store.Store) error {
	if err := testenv.CleanDirtyTables(ctx, s.ShardDB().DB); err != nil {
		return err
	}
	if s.Sharded() {
		return testenv.CleanDirtyTables(ctx, s.GlobalDB().DB)
	}
	return nil
}
