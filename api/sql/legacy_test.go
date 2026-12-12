package migrations_test

import (
	"strings"
	"testing"

	"github.com/dhoinka/clock-in/api-go/internal/testsupport"
	migrations "github.com/dhoinka/clock-in/api-go/sql"
	"github.com/jackc/pgx/v5/pgxpool"
)

func legacyDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testsupport.Postgres(t)
	// The final single-user schema has the same business tables as version 1.
	_, err := pool.Exec(t.Context(), `
 DROP TABLE goose_db_version;
 CREATE TABLE databasechangelog(id text, author text, exectype text);
 INSERT INTO databasechangelog VALUES
 ('1-single-user-baseline','clock-in','EXECUTED'),('2-persist-holidays','clock-in','EXECUTED');
 INSERT INTO workday(date,balance) VALUES ('2026-01-02',3600000000000);
 INSERT INTO snapshot VALUES (1,1);
 INSERT INTO time_entry(workday_id,start_ts,end_ts) VALUES (1,'2026-01-02 08:00','2026-01-02 17:00');
 INSERT INTO setting VALUES (1,28800000000000,1800000000000,31);
 INSERT INTO event(title,type,start_date,end_date) VALUES ('Leave','VACATION','2026-01-05','2026-01-06');
 INSERT INTO holiday_sync VALUES (2026,now())`)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestAdoptLiquibase(t *testing.T) {
	ctx := t.Context()
	pool := legacyDatabase(t)
	for run := 0; run < 2; run++ {
		if err := migrations.Up(ctx, pool); err != nil {
			t.Fatal(err)
		}
		var ok bool
		err := pool.QueryRow(ctx, `
  SELECT (SELECT count(*) FROM goose_db_version WHERE version_id=1 AND is_applied)=1
   AND (SELECT count(*) FROM databasechangelog)=2
   AND (SELECT coalesce(workday_id,0) FROM snapshot WHERE id=1)=$1
   AND (SELECT working_hours FROM setting WHERE id=1)=28800000000000
   AND (SELECT title FROM event WHERE id=1)='Leave'
   AND (SELECT sync_year FROM holiday_sync)=2026
   AND (SELECT start_ts FROM time_entry WHERE id=1)='2026-01-02 08:00'`, run).Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("startup %d: unexpected state %v", run, err)
		}
		if _, err := pool.Exec(ctx, "UPDATE snapshot SET workday_id=1"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRejectOrRollBackLegacyAdoption(t *testing.T) {
	for _, tc := range []struct{ name, change, want string }{
		{"unknown history", "DELETE FROM databasechangelog WHERE id='2-persist-holidays'", "changesets"},
		{"wrong type", "ALTER TABLE workday ALTER COLUMN gross TYPE numeric", "workday"},
		{"missing ID sequence", "ALTER TABLE event ALTER COLUMN id DROP IDENTITY", "ID sequences"},
		{"missing cascade", "ALTER TABLE time_entry DROP CONSTRAINT fk_time_entry_workday", "foreign keys"},
		{"failed checkpoint reset", "ALTER TABLE snapshot ADD CONSTRAINT force_failure CHECK (workday_id IS NOT NULL)", "force_failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			pool := legacyDatabase(t)
			if _, err := pool.Exec(ctx, tc.change); err != nil {
				t.Fatal(err)
			}
			if err := migrations.Up(ctx, pool); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			var intact bool
			err := pool.QueryRow(ctx, "SELECT to_regclass('goose_db_version') IS NULL AND workday_id=1 FROM snapshot WHERE id=1").Scan(&intact)
			if err != nil || !intact {
				t.Fatalf("adoption left partial state: %v", err)
			}
		})
	}
}

func TestAdoptAfterFailedBaselineAttempt(t *testing.T) {
	ctx := t.Context()
	pool := testsupport.Postgres(t)
	// Reproduce a Goose startup that initialized its history table before
	// finding existing Liquibase tables and rolling back baseline version 1.
	_, err := pool.Exec(ctx, `
 DELETE FROM goose_db_version WHERE version_id=1;
 CREATE TABLE databasechangelog(id text, author text, exectype text);
 INSERT INTO databasechangelog VALUES
 ('1-single-user-baseline','clock-in','EXECUTED'),('2-persist-holidays','clock-in','EXECUTED')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM goose_db_version WHERE version_id=1").Scan(&count); err != nil || count != 1 {
		t.Fatalf("baseline count %d: %v", count, err)
	}
}
