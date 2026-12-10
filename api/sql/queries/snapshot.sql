-- name: EnsureSnapshot :exec
INSERT INTO snapshot (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

-- name: LockSnapshot :one
SELECT id FROM snapshot WHERE id = 1 FOR UPDATE;

-- name: GetSnapshotWorkday :one
SELECT workday.* FROM snapshot JOIN workday ON workday.id = snapshot.workday_id
WHERE snapshot.id = 1;

-- name: InvalidateSnapshot :exec
UPDATE snapshot SET workday_id = NULL WHERE id = 1 AND workday_id IS NOT NULL;

-- name: InvalidateSnapshotFrom :exec
UPDATE snapshot SET workday_id = NULL
FROM workday
WHERE snapshot.id = 1 AND workday.id = snapshot.workday_id AND workday.date >= $1;

-- name: AdvanceSnapshot :exec
UPDATE snapshot SET workday_id = target.id
FROM workday AS target
WHERE snapshot.id = 1 AND target.id = sqlc.arg(workday_id)
  AND (
    snapshot.workday_id IS NULL
    OR target.date > (SELECT date FROM workday WHERE id = snapshot.workday_id)
  );
