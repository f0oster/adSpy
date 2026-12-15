-- name: PruneVersions :execrows
-- Deletes versions older than the cutoff. The current version of an object
-- is always kept, however old, so every object keeps its latest state.
DELETE FROM ObjectVersions v
USING Objects o
WHERE v.object_id = o.object_id
  AND o.domain_id = sqlc.arg(domain_id)
  AND v.observed_at < sqlc.arg(cutoff)
  AND v.version_id IS DISTINCT FROM o.current_version_id;

-- name: PrunePollFailures :execrows
DELETE FROM PollFailures
WHERE domain_id = sqlc.arg(domain_id) AND occurred_at < sqlc.arg(cutoff);

-- name: PrunePollGaps :execrows
DELETE FROM PollGaps
WHERE domain_id = sqlc.arg(domain_id) AND ended_at < sqlc.arg(cutoff);
