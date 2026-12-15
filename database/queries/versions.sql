-- name: InsertVersion :one
INSERT INTO ObjectVersions (
    object_id, usn_changed, dc_invocation_id, change_type, observed_at, when_changed,
    attributes_snapshot, modified_by
)
VALUES (
    sqlc.arg(object_id), sqlc.arg(usn_changed), sqlc.arg(dc_invocation_id), sqlc.arg(change_type),
    sqlc.arg(observed_at), sqlc.arg(when_changed), sqlc.arg(attributes_snapshot), sqlc.arg(modified_by)
)
RETURNING version_id;

-- name: GetVersionSnapshot :one
SELECT attributes_snapshot
FROM ObjectVersions
WHERE version_id = $1;
