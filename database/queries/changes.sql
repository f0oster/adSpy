-- name: InsertAttributeChange :exec
INSERT INTO AttributeChanges (
    version_id, attribute_schema_id, old_value, new_value, added_values, removed_values
)
VALUES (
    sqlc.arg(version_id), sqlc.arg(attribute_schema_id), sqlc.arg(old_value), sqlc.arg(new_value),
    sqlc.arg(added_values), sqlc.arg(removed_values)
);
