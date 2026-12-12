package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

// Only the final single-user Liquibase schema is equivalent to Goose version 1.
// Use the same advisory lock as Goose so replicas cannot race the handover.
func adoptLiquibase(ctx context.Context, db *sql.DB, lockID int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		return err
	}
	var legacy, versioned bool
	err = tx.QueryRowContext(ctx, `
 SELECT to_regclass(format('%I.databasechangelog',current_schema())) IS NOT NULL,
        to_regclass(format('%I.goose_db_version',current_schema())) IS NOT NULL`).Scan(&legacy, &versioned)
	if err != nil || !legacy {
		return err
	}
	if versioned {
		// A previous failed baseline attempt may have created only version zero.
		var applied bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT FROM goose_db_version WHERE version_id > 0)").Scan(&applied); err != nil {
			return err
		}
		if applied {
			return nil
		}
	}
	if err := validateLiquibase(ctx, tx); err != nil {
		return err
	}

	store, err := database.NewStore(database.DialectPostgres, goose.DefaultTablename)
	if err != nil {
		return err
	}
	if !versioned {
		if err := store.CreateVersionTable(ctx, tx); err != nil {
			return err
		}
		if err := store.Insert(ctx, tx, database.InsertRequest{Version: 0}); err != nil {
			return err
		}
	}
	if err := store.Insert(ctx, tx, database.InsertRequest{Version: 1}); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE snapshot SET workday_id = NULL WHERE id = 1"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	slog.Info("Adopted single-user Liquibase schema as Goose version 1")
	return nil
}

func validateLiquibase(ctx context.Context, tx *sql.Tx) error {
	var known bool
	if err := tx.QueryRowContext(ctx, `
 SELECT count(*) = 2 AND count(DISTINCT id) FILTER (
  WHERE author = 'clock-in' AND exectype IN ('EXECUTED','RERAN')
    AND id IN ('1-single-user-baseline','2-persist-holidays')
 ) = 2 FROM databasechangelog`).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errors.New("expected the single-user baseline and persisted holidays changesets")
	}

	// Compare the actual columns as well as the history. Order matters for
	// generated SELECT * scans. A trailing ! denotes NOT NULL.
	var mismatch string
	err := tx.QueryRowContext(ctx, `
 WITH expected(name, columns) AS (VALUES
 ('workday','id:int8! date:date! gross:int8 balance:int8'),
 ('time_entry','id:int8! workday_id:int8! start_ts:timestamp end_ts:timestamp duration:varchar(255) type:varchar(32)!'),
 ('snapshot','id:int8! workday_id:int8'),
 ('setting','id:int8! working_hours:int8! break_time:int8! working_days:int8!'),
 ('event','id:int8! title:varchar(255) all_day:bool! type:varchar(100) status:varchar(20) start_date:date end_date:date'),
 ('holiday_sync','sync_year:int4! fetched_at:timestamp!')
 ), actual AS (
 SELECT table_name, string_agg(column_name || ':' || udt_name ||
   coalesce('(' || character_maximum_length || ')','') ||
   CASE WHEN is_nullable='NO' THEN '!' ELSE '' END, ' ' ORDER BY ordinal_position) AS columns
 FROM information_schema.columns WHERE table_schema=current_schema() GROUP BY table_name
 )
 SELECT name FROM expected LEFT JOIN actual ON name=table_name
 WHERE expected.columns IS DISTINCT FROM actual.columns LIMIT 1`).Scan(&mismatch)
	if err == nil {
		return fmt.Errorf("incompatible columns in %s", mismatch)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if err := tx.QueryRowContext(ctx, `
 SELECT count(*) = 9
   AND pg_get_serial_sequence('workday','id') IS NOT NULL
   AND pg_get_serial_sequence('event','id') IS NOT NULL
   AND pg_get_serial_sequence('time_entry','id') IS NOT NULL
 FROM pg_constraint
 WHERE connamespace=current_schema()::regnamespace AND convalidated AND
 (conrelid::regclass::text,pg_get_constraintdef(oid)) IN (
 ('workday','PRIMARY KEY (id)'), ('workday','UNIQUE (date)'),
 ('setting','PRIMARY KEY (id)'), ('event','PRIMARY KEY (id)'),
 ('holiday_sync','PRIMARY KEY (sync_year)'), ('snapshot','PRIMARY KEY (id)'),
 ('time_entry','PRIMARY KEY (id)'),
 ('time_entry','FOREIGN KEY (workday_id) REFERENCES workday(id) ON DELETE CASCADE'),
 ('snapshot','FOREIGN KEY (workday_id) REFERENCES workday(id) ON DELETE SET NULL')
 )`).Scan(&known); err != nil {
		return err
	}
	if !known {
		return errors.New("incompatible ID sequences or primary, unique or foreign keys")
	}
	return nil
}
