-- name: ListObjectsForWeb :many
SELECT object_id, object_type, distinguishedName, updated_at, deleted_at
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
SELECT object_id, object_type, distinguishedName, updated_at, deleted_at
FROM Objects
WHERE object_id = $1;

-- name: GetObjectTimeline :many
SELECT version_id, usn_changed, change_type, observed_at, when_changed, attributes_snapshot, modified_by
FROM ObjectVersions
WHERE object_id = $1
ORDER BY version_id DESC;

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
