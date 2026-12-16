-- name: ListObjectsForWeb :many
SELECT object_id, object_type, distinguishedName, naming_context, updated_at, deleted_at
FROM Objects
WHERE (sqlc.arg(include_deleted)::boolean OR deleted_at IS NULL)
  AND (sqlc.arg(object_type)::text = '' OR object_type = sqlc.arg(object_type))
  AND (sqlc.arg(search)::text = '' OR distinguishedName ILIKE '%' || sqlc.arg(search) || '%' ESCAPE '\')
  AND (sqlc.arg(naming_context)::text = '' OR naming_context = sqlc.arg(naming_context))
-- Most recently changed first. The UI says so.
ORDER BY updated_at DESC, object_id
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: CountObjectsForWeb :one
SELECT COUNT(*) as total
FROM Objects
WHERE (sqlc.arg(include_deleted)::boolean OR deleted_at IS NULL)
  AND (sqlc.arg(object_type)::text = '' OR object_type = sqlc.arg(object_type))
  AND (sqlc.arg(search)::text = '' OR distinguishedName ILIKE '%' || sqlc.arg(search) || '%' ESCAPE '\')
  AND (sqlc.arg(naming_context)::text = '' OR naming_context = sqlc.arg(naming_context));

-- name: GetObjectByID :one
SELECT object_id, object_type, distinguishedName, naming_context, updated_at, deleted_at
FROM Objects
WHERE object_id = $1;

-- name: GetObjectTimeline :many
-- One page of an object's versions, newest first, without the snapshots.
-- gap_started_at and gap_ended_at are set when the version was recorded
-- while catching up after a period without polling.
-- number is the version's place in the object's history, counting from 1.
-- With attribute set, only versions that changed that attribute are returned.
SELECT v.version_id, v.usn_changed, v.change_type, v.observed_at, v.when_changed, v.modified_by,
       g.started_at AS gap_started_at, g.ended_at AS gap_ended_at,
       (SELECT count(*) FROM ObjectVersions x
        WHERE x.object_id = v.object_id AND x.version_id <= v.version_id)::bigint AS number,
       COALESCE((
           SELECT array_agg(s.ldap_display_name ORDER BY s.ldap_display_name)
           FROM AttributeChanges ac
           JOIN AttributeSchemas s ON s.object_guid = ac.attribute_schema_id
           WHERE ac.version_id = v.version_id
       ), '{}')::text[] AS attributes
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
  AND (sqlc.arg(attribute)::text = '' OR EXISTS (
           SELECT 1 FROM AttributeChanges ac
           JOIN AttributeSchemas s ON s.object_guid = ac.attribute_schema_id
           WHERE ac.version_id = v.version_id
             AND lower(s.ldap_display_name) = lower(sqlc.arg(attribute))
       ))
ORDER BY v.version_id DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: CountObjectTimeline :one
-- How many versions GetObjectTimeline has to page through.
SELECT count(*) FROM ObjectVersions v
WHERE v.object_id = sqlc.arg(object_id)
  AND (sqlc.arg(attribute)::text = '' OR EXISTS (
           SELECT 1 FROM AttributeChanges ac
           JOIN AttributeSchemas s ON s.object_guid = ac.attribute_schema_id
           WHERE ac.version_id = v.version_id
             AND lower(s.ldap_display_name) = lower(sqlc.arg(attribute))
       ));

-- name: GetObjectSummary :one
-- When an object was first and last recorded, how many versions it has, and
-- which attributes have ever changed on it.
SELECT count(*) AS versions,
       min(v.observed_at)::timestamptz AS first_seen_at,
       max(COALESCE(v.when_changed, v.observed_at))::timestamptz AS last_changed_at,
       COALESCE((
           SELECT array_agg(DISTINCT s.ldap_display_name ORDER BY s.ldap_display_name)
           FROM AttributeChanges ac
           JOIN ObjectVersions cv ON cv.version_id = ac.version_id
           JOIN AttributeSchemas s ON s.object_guid = ac.attribute_schema_id
           WHERE cv.object_id = sqlc.arg(object_id)
       ), '{}')::text[] AS changed_attributes
FROM ObjectVersions v
WHERE v.object_id = sqlc.arg(object_id);

-- name: ListRecentPollFailures :many
-- Objects the poller could not record, newest first.
SELECT failure_id, object_id, distinguishedName, usn_changed, error, occurred_at
FROM PollFailures
ORDER BY failure_id DESC
LIMIT sqlc.arg(row_limit);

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
ORDER BY object_type;

-- name: ListRecentChanges :many
-- The change feed: versions across all objects, newest first. Baseline
-- versions are left out unless they are asked for, because the first sync
-- records one for every object in the directory. "before" continues from a
-- change already fetched; unlike an offset, it is not moved by new changes.
SELECT v.version_id, v.object_id, o.distinguishedName, o.object_type, o.deleted_at, v.change_type,
       v.usn_changed, v.observed_at, v.when_changed,
       COALESCE((
           SELECT array_agg(s.ldap_display_name ORDER BY s.ldap_display_name)
           FROM AttributeChanges ac
           JOIN AttributeSchemas s ON s.object_guid = ac.attribute_schema_id
           WHERE ac.version_id = v.version_id
       ), '{}')::text[] AS attributes
FROM ObjectVersions v
JOIN Objects o ON o.object_id = v.object_id
WHERE (sqlc.narg(before)::bigint IS NULL OR v.version_id < sqlc.narg(before))
  AND (sqlc.arg(object_type)::text = '' OR o.object_type = sqlc.arg(object_type))
  AND (v.change_type = sqlc.arg(change_type)::text
       OR (sqlc.arg(change_type)::text = '' AND v.change_type <> 'baseline'))
  AND (sqlc.arg(search)::text = '' OR o.distinguishedName ILIKE '%' || sqlc.arg(search) || '%' ESCAPE '\')
  AND (sqlc.narg(since)::timestamptz IS NULL OR v.observed_at >= sqlc.narg(since))
  AND (sqlc.narg(until)::timestamptz IS NULL OR v.observed_at < sqlc.narg(until))
  AND (sqlc.arg(attribute)::text = '' OR EXISTS (
           SELECT 1
           FROM AttributeChanges ac
           JOIN AttributeSchemas s ON s.object_guid = ac.attribute_schema_id
           WHERE ac.version_id = v.version_id
             AND lower(s.ldap_display_name) = lower(sqlc.arg(attribute))
       ))
ORDER BY v.version_id DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: ListChangedAttributes :many
-- Names of the attributes that have at least one recorded change.
SELECT s.ldap_display_name
FROM AttributeSchemas s
WHERE EXISTS (SELECT 1 FROM AttributeChanges ac WHERE ac.attribute_schema_id = s.object_guid)
ORDER BY s.ldap_display_name;

-- name: GetVersion :one
SELECT v.version_id, v.object_id, v.usn_changed, v.change_type, v.observed_at, v.when_changed,
       v.modified_by, v.attributes_snapshot,
       o.object_type, o.distinguishedName, o.naming_context, o.updated_at, o.deleted_at,
       COALESCE((SELECT max(p.version_id) FROM ObjectVersions p
        WHERE p.object_id = v.object_id AND p.version_id < v.version_id), 0)::bigint AS previous_version_id,
       COALESCE((SELECT min(n.version_id) FROM ObjectVersions n
        WHERE n.object_id = v.object_id AND n.version_id > v.version_id), 0)::bigint AS next_version_id
FROM ObjectVersions v
JOIN Objects o ON o.object_id = v.object_id
WHERE v.version_id = $1;

-- name: ListSingleValuedAttributes :many
SELECT ldap_display_name FROM AttributeSchemas WHERE is_single_valued;

-- name: GetObjectByDN :one
SELECT object_id, object_type, distinguishedName, naming_context, updated_at, deleted_at
FROM Objects
WHERE lower(distinguishedName) = lower(sqlc.arg(dn)::text)
ORDER BY (deleted_at IS NULL) DESC, updated_at DESC
LIMIT 1;

-- name: ListNamingContexts :many
-- The directory partitions that have recorded objects, largest first.
SELECT naming_context, count(*) AS objects
FROM Objects
GROUP BY naming_context
ORDER BY count(*) DESC, naming_context;
