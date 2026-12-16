-- name: GetObjectState :one
SELECT distinguishedName, object_type, naming_context, last_processed_usn, current_version_id, deleted_at
FROM Objects
WHERE object_id = $1
FOR UPDATE;

-- name: InsertObject :exec
INSERT INTO Objects (object_id, object_type, distinguishedName, naming_context, domain_id, deleted_at)
VALUES (
    sqlc.arg(object_id), sqlc.arg(object_type), sqlc.arg(distinguished_name),
    sqlc.arg(naming_context), sqlc.arg(domain_id), sqlc.narg(deleted_at)
);

-- name: UpdateObjectVersion :exec
UPDATE Objects
SET object_type = sqlc.arg(object_type),
    distinguishedName = sqlc.arg(distinguished_name),
    last_processed_usn = sqlc.arg(last_processed_usn),
    current_version_id = sqlc.arg(current_version_id),
    deleted_at = sqlc.narg(deleted_at),
    updated_at = now()
WHERE object_id = sqlc.arg(object_id);

-- name: UpdateObjectUSN :exec
UPDATE Objects
SET last_processed_usn = sqlc.arg(last_processed_usn)
WHERE object_id = sqlc.arg(object_id);

-- name: UpdateObjectNamingContext :exec
UPDATE Objects
SET naming_context = sqlc.arg(naming_context)
WHERE object_id = sqlc.arg(object_id);

-- name: ClearObjectUSNs :exec
-- USNs are local to a domain controller, so they are cleared when the poller
-- starts following a different one.
UPDATE Objects
SET last_processed_usn = NULL
WHERE domain_id = $1;
