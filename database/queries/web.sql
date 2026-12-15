-- name: ListObjectsForWeb :many
SELECT object_id, object_type, distinguishedName, naming_context, updated_at, deleted_at
FROM Objects
WHERE deleted_at IS NULL
  AND (sqlc.arg(object_type)::text = '' OR object_type = sqlc.arg(object_type))
  AND (sqlc.arg(search)::text = '' OR distinguishedName ILIKE '%' || sqlc.arg(search) || '%')
ORDER BY updated_at DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: CountObjectsForWeb :one
SELECT COUNT(*) as total
FROM Objects
WHERE deleted_at IS NULL
  AND (sqlc.arg(object_type)::text = '' OR object_type = sqlc.arg(object_type))
  AND (sqlc.arg(search)::text = '' OR distinguishedName ILIKE '%' || sqlc.arg(search) || '%');

-- name: GetObjectByID :one
SELECT object_id, object_type, distinguishedName, naming_context, updated_at, deleted_at
FROM Objects
WHERE object_id = $1;

-- name: GetObjectTimeline :many
-- One page of an object's versions, newest first, without the snapshots.
-- gap_started_at and gap_ended_at are set when the version was recorded
-- while catching up after a period without polling.
SELECT v.version_id, v.usn_changed, v.change_type, v.observed_at, v.when_changed, v.modified_by,
       g.started_at AS gap_started_at, g.ended_at AS gap_ended_at
FROM ObjectVersions v
LEFT JOIN LATERAL (
    SELECT pg.started_at, pg.ended_at
    FROM PollGaps pg
    WHERE pg.dc_invocation_id = v.dc_invocation_id
      AND v.usn_changed BETWEEN pg.usn_from AND pg.usn_to
    ORDER BY pg.gap_id DESC
    LIMIT 1
) g ON true
WHERE v.object_id = sqlc.arg(object_id)
ORDER BY v.version_id DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: CountObjectVersions :one
SELECT count(*) FROM ObjectVersions WHERE object_id = $1;

-- name: GetVersionChanges :many
SELECT ac.attribute_schema_id, s.ldap_display_name, s.is_single_valued,
       ac.old_value, ac.new_value, ac.added_values, ac.removed_values
FROM AttributeChanges ac
JOIN AttributeSchemas s ON ac.attribute_schema_id = s.object_guid
WHERE ac.version_id = $1
ORDER BY s.ldap_display_name;

-- name: GetObjectTypes :many
SELECT DISTINCT object_type
FROM Objects
WHERE deleted_at IS NULL
ORDER BY object_type;
