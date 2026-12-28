package testenv

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"net/url"
	"strings"
	"sync"

	"github.com/uptrace/bun/driver/pgdriver"
)

var readyTemplates sync.Map // templateDSN -> templateDBName

func lockID(key string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("va_testenv:" + key))
	return int64(h.Sum64())
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func databaseName(dsn string) (string, *url.URL, error) {
	parsed, err := url.Parse(dsn)
	if err != nil {
		return "", nil, err
	}
	name := strings.TrimPrefix(parsed.Path, "/")
	if len(name) > maxDatabaseName {
		panic(fmt.Sprintf("testenv: database name %q is %d bytes and Postgres keeps %d: shorten the suite's name", name, len(name), maxDatabaseName))
	}
	return name, parsed, nil
}

func withAdminLock(ctx context.Context, dsn, lockKey string, fn func(conn *sql.Conn, name string, parsed *url.URL) error) error {
	name, parsed, err := databaseName(dsn)
	if err != nil {
		return err
	}
	adminURL := *parsed
	adminURL.Path = "/postgres"
	db := sql.OpenDB(pgdriver.NewConnector(
		pgdriver.WithDSN(adminURL.String()),
		pgdriver.WithReadTimeout(0),
	))
	defer db.Close()

	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	id := lockID(lockKey)
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", id); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", id)
	}()

	return fn(conn, name, parsed)
}

// EnsureTemplate ensures a Postgres template database exists for the given suffix (under
// baseDSN's "_test" naming) and has been prepared once by prepare. A template is marked
// IS_TEMPLATE = true only after prepare succeeds, so a crashed preparation is rebuilt cleanly
// by the next caller. Returns the template database name.
func EnsureTemplate(ctx context.Context, baseDSN, suffix string, prepare func(templateDSN string) error) (string, error) {
	templateDSN := strings.Replace(baseDSN, "_test", "_"+suffix+"_test", 1)
	if cached, ok := readyTemplates.Load(templateDSN); ok {
		return cached.(string), nil
	}

	var templateName string
	err := withAdminLock(ctx, templateDSN, "tpl:"+suffix, func(conn *sql.Conn, name string, _ *url.URL) error {
		if !strings.HasSuffix(name, "_test") {
			return fmt.Errorf("testenv: refusing to build template %q: must end in _test", name)
		}
		var isTemplate bool
		err := conn.QueryRowContext(ctx, "SELECT datistemplate FROM pg_database WHERE datname = $1", name).Scan(&isTemplate)
		if err == nil && isTemplate {
			templateName = name
			return nil
		}
		if err == nil {
			// Partially created template from an aborted run: drop and recreate.
			if _, err := conn.ExecContext(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(name)+" WITH (FORCE)"); err != nil {
				return fmt.Errorf("testenv: drop stale template %s: %w", name, err)
			}
		} else if err != sql.ErrNoRows {
			return err
		}

		if _, err := conn.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(name)); err != nil {
			return fmt.Errorf("testenv: create template %s: %w", name, err)
		}
		if err := prepare(templateDSN); err != nil {
			_, _ = conn.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+quoteIdent(name)+" WITH (FORCE)")
			return err
		}
		if _, err := conn.ExecContext(ctx,
			"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", name); err != nil {
			return fmt.Errorf("testenv: terminate backends on template %s: %w", name, err)
		}
		if _, err := conn.ExecContext(ctx, "ALTER DATABASE "+quoteIdent(name)+" IS_TEMPLATE = true"); err != nil {
			return fmt.Errorf("testenv: mark template %s: %w", name, err)
		}
		templateName = name
		return nil
	})
	if err != nil {
		return "", err
	}
	readyTemplates.Store(templateDSN, templateName)
	return templateName, nil
}

// CloneDatabase creates a suite database named after name by cloning templateDBName (~15ms
// instead of running full migrations). When recreate is false and the database already exists,
// it is kept as-is; when recreate is true, an existing database is dropped and cloned fresh.
func CloneDatabase(ctx context.Context, baseDSN, name, templateDBName string, recreate bool) (string, error) {
	own := strings.Replace(baseDSN, "_test", "_"+name+"_test", 1)
	err := withAdminLock(ctx, own, "clone:"+templateDBName, func(conn *sql.Conn, dbName string, _ *url.URL) error {
		if !strings.HasSuffix(dbName, "_test") {
			return fmt.Errorf("testenv: refusing to clone %q: must end in _test", dbName)
		}
		var exists bool
		if err := conn.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", dbName).Scan(&exists); err != nil {
			return err
		}
		if exists {
			if !recreate {
				return nil
			}
			if _, err := conn.ExecContext(ctx, "DROP DATABASE "+quoteIdent(dbName)+" WITH (FORCE)"); err != nil {
				return fmt.Errorf("testenv: drop database %s: %w", dbName, err)
			}
		}
		if _, err := conn.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(dbName)+" TEMPLATE "+quoteIdent(templateDBName)); err != nil {
			return fmt.Errorf("testenv: clone database %s from %s: %w", dbName, templateDBName, err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return own, nil
}

// FreezeSeedRows snapshots every row currently present in every non-empty public table
// (except goose version tables and data_change_starts) into _test_meta.seed_rows and installs
// BEFORE UPDATE/DELETE/TRUNCATE triggers that reject any mutation of those rows.
//
// Call FreezeSeedRows once inside a template preparation callback after inserting baseline
// seed rows and before EnableDirtyTracking. CleanDirtyTables then deletes only rows added
// after FreezeSeedRows, preserving the frozen seed rows across tests.
func FreezeSeedRows(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
CREATE SCHEMA IF NOT EXISTS _test_meta;
CREATE TABLE IF NOT EXISTS _test_meta.seed_tables (
	table_name text PRIMARY KEY,
	pk_expr    text NOT NULL
);
CREATE TABLE IF NOT EXISTS _test_meta.seed_rows (
	table_name text NOT NULL,
	pk         text NOT NULL,
	PRIMARY KEY (table_name, pk)
);
CREATE OR REPLACE FUNCTION _test_meta.guard_immutable_seed() RETURNS trigger AS $$
DECLARE
	row_json jsonb := to_jsonb(OLD);
	pk_cols  text[] := string_to_array(TG_ARGV[0], ',');
	pk_vals  text[] := ARRAY[]::text[];
	col      text;
	pk_key   text;
BEGIN
	FOREACH col IN ARRAY pk_cols LOOP
		pk_vals := array_append(pk_vals, COALESCE(row_json ->> col, ''));
	END LOOP;
	pk_key := array_to_string(pk_vals, chr(31));
	IF EXISTS (
		SELECT 1 FROM _test_meta.seed_rows
		WHERE table_name = TG_TABLE_NAME AND pk = pk_key
	) THEN
		RAISE EXCEPTION 'immutable test seed row in % (pk=%): create a test-owned row instead of modifying seed data',
			TG_TABLE_NAME, replace(pk_key, chr(31), ',');
	END IF;
	IF TG_OP = 'DELETE' THEN
		RETURN OLD;
	END IF;
	RETURN NEW;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER;
CREATE OR REPLACE FUNCTION _test_meta.guard_immutable_seed_truncate() RETURNS trigger AS $$
BEGIN
	RAISE EXCEPTION 'immutable test seed table %: TRUNCATE is forbidden on a seeded database', TG_TABLE_NAME;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER;
DO $$
DECLARE
	t         text;
	has_rows  boolean;
	pk_cols   text[];
	pk_expr   text;
	pk_arg    text;
BEGIN
	FOR t IN
		SELECT tablename FROM pg_tables
		WHERE schemaname = 'public'
		  AND tablename NOT LIKE 'goose\_%'
		  AND tablename <> 'data_change_starts'
	LOOP
		EXECUTE format('SELECT EXISTS (SELECT 1 FROM public.%I LIMIT 1)', t) INTO has_rows;
		IF NOT has_rows THEN
			CONTINUE;
		END IF;

		SELECT array_agg(a.attname ORDER BY u.ord)
		INTO pk_cols
		FROM pg_index i
		JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS u(attnum, ord) ON true
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = u.attnum
		WHERE i.indrelid = format('public.%I', t)::regclass
		  AND i.indisprimary;

		IF pk_cols IS NULL OR array_length(pk_cols, 1) IS NULL THEN
			RAISE EXCEPTION 'testenv.FreezeSeedRows: table public.% has seed rows but no primary key', t;
		END IF;

		SELECT 'concat_ws(chr(31), ' || string_agg(format('COALESCE(to_jsonb(_r) ->> %L, '''')', u.c), ', ' ORDER BY u.ord) || ')'
		INTO pk_expr
		FROM unnest(pk_cols) WITH ORDINALITY AS u(c, ord);

		pk_arg := array_to_string(pk_cols, ',');

		INSERT INTO _test_meta.seed_tables (table_name, pk_expr)
		VALUES (t, pk_expr)
		ON CONFLICT (table_name) DO UPDATE SET pk_expr = EXCLUDED.pk_expr;

		EXECUTE format(
			'INSERT INTO _test_meta.seed_rows (table_name, pk) SELECT %L, %s FROM public.%I AS _r ON CONFLICT DO NOTHING',
			t, pk_expr, t
		);

		EXECUTE format('DROP TRIGGER IF EXISTS _test_immutable_seed ON public.%I', t);
		EXECUTE format(
			'CREATE TRIGGER _test_immutable_seed BEFORE UPDATE OR DELETE ON public.%I FOR EACH ROW EXECUTE FUNCTION _test_meta.guard_immutable_seed(%L)',
			t, pk_arg
		);
		EXECUTE format('ALTER TABLE public.%I ENABLE ALWAYS TRIGGER _test_immutable_seed', t);

		EXECUTE format('DROP TRIGGER IF EXISTS _test_immutable_seed_truncate ON public.%I', t);
		EXECUTE format(
			'CREATE TRIGGER _test_immutable_seed_truncate BEFORE TRUNCATE ON public.%I FOR EACH STATEMENT EXECUTE FUNCTION _test_meta.guard_immutable_seed_truncate()',
			t
		);
		EXECUTE format('ALTER TABLE public.%I ENABLE ALWAYS TRIGGER _test_immutable_seed_truncate', t);
	END LOOP;
END $$;`)
	return err
}

// EnableDirtyTracking installs a lightweight statement-level AFTER INSERT trigger on every
// public table (except goose version tables and data_change_starts) recording modified table
// names into _test_meta.dirty. CleanDirtyTables then deletes only those tables instead of
// scanning all ~120 tables between tests.
func EnableDirtyTracking(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
CREATE SCHEMA IF NOT EXISTS _test_meta;
CREATE UNLOGGED TABLE IF NOT EXISTS _test_meta.dirty (name text);
CREATE OR REPLACE FUNCTION _test_meta.mark_dirty() RETURNS trigger AS $$
BEGIN
	INSERT INTO _test_meta.dirty (name) VALUES (TG_TABLE_NAME);
	RETURN NULL;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER;
DO $$
DECLARE t text;
BEGIN
	FOR t IN
		SELECT tablename FROM pg_tables
		WHERE schemaname = 'public'
		  AND tablename NOT LIKE 'goose\_%'
		  AND tablename <> 'data_change_starts'
	LOOP
		IF NOT EXISTS (
			SELECT 1 FROM pg_trigger
			WHERE tgrelid = format('public.%I', t)::regclass
			  AND tgname = '_test_dirty_t'
		) THEN
			EXECUTE format('CREATE TRIGGER _test_dirty_t AFTER INSERT ON public.%I FOR EACH STATEMENT EXECUTE FUNCTION _test_meta.mark_dirty()', t);
			EXECUTE format('ALTER TABLE public.%I ENABLE ALWAYS TRIGGER _test_dirty_t', t);
		END IF;
	END LOOP;
END $$;`)
	return err
}

// CleanDirtyTables deletes all non-seed rows from every table recorded in _test_meta.dirty
// under session_replication_role = replica, leaving untouched tables and any rows frozen by
// FreezeSeedRows intact.
func CleanDirtyTables(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
DO $$
DECLARE
	t          text;
	has_seeds  boolean := to_regclass('_test_meta.seed_tables') IS NOT NULL;
	pk_expr    text;
BEGIN
	SET LOCAL session_replication_role = replica;
	FOR t IN
		WITH popped AS (DELETE FROM _test_meta.dirty RETURNING name)
		SELECT DISTINCT name FROM popped
	LOOP
		pk_expr := NULL;
		IF has_seeds THEN
			SELECT st.pk_expr INTO pk_expr
			FROM _test_meta.seed_tables AS st
			WHERE st.table_name = t;
		END IF;
		IF pk_expr IS NOT NULL THEN
			EXECUTE format(
				'DELETE FROM public.%I AS _r WHERE NOT ((%s) IN (SELECT pk FROM _test_meta.seed_rows WHERE table_name = %L))',
				t, pk_expr, t
			);
		ELSE
			EXECUTE format('DELETE FROM public.%I', t);
		END IF;
	END LOOP;
END $$;`)
	return err
}
