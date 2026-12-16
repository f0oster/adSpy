-- name: InsertDomain :exec
INSERT INTO Domains (domain_id, domain_name, domain_controller, dc_invocation_id)
VALUES (sqlc.arg(domain_id), sqlc.arg(domain_name), sqlc.arg(domain_controller), sqlc.arg(dc_invocation_id))
ON CONFLICT (domain_id) DO NOTHING;

-- name: GetDomainSyncState :one
SELECT domain_controller, dc_invocation_id, last_processed_usn
FROM Domains
WHERE domain_id = $1;

-- name: ResetDomainSyncState :exec
UPDATE Domains
SET domain_controller = sqlc.arg(domain_controller),
    dc_invocation_id = sqlc.arg(dc_invocation_id),
    last_processed_usn = 0
WHERE domain_id = sqlc.arg(domain_id);

-- name: UpdateDomainLastProcessedUSN :exec
-- Moves the cursor. The poller is caught up at this point.
UPDATE Domains
SET last_processed_usn = sqlc.arg(last_processed_usn),
    last_success_at = now()
WHERE domain_id = sqlc.arg(domain_id);

-- name: ListSyncedNamingContexts :many
SELECT naming_context
FROM SyncedNamingContexts
WHERE domain_id = $1
ORDER BY naming_context;

-- name: ClearSyncedNamingContexts :exec
DELETE FROM SyncedNamingContexts
WHERE domain_id = $1;

-- name: InsertSyncedNamingContexts :exec
INSERT INTO SyncedNamingContexts (domain_id, naming_context)
SELECT sqlc.arg(domain_id)::uuid, unnest(sqlc.arg(naming_contexts)::text[]);

-- name: RecordProgress :exec
-- Records that a page of objects was stored.
UPDATE Domains
SET progress_at = now()
WHERE domain_id = $1;

-- name: RecordHeartbeat :exec
-- Records that the domain controller was reached. If there is nothing new to
-- process, the poller is also caught up. A highest USN below the processed
-- one is neither: the domain controller has lost changes adSpy has seen.
--
-- After a silence, such as a restart, the time without progress is counted
-- from now, so that the poller gets a chance to catch up.
UPDATE Domains
SET highest_usn = sqlc.arg(highest_usn),
    last_poll_at = now(),
    last_success_at = CASE
        WHEN sqlc.arg(highest_usn) = last_processed_usn THEN now()
        ELSE last_success_at
    END,
    progress_at = CASE
        WHEN sqlc.arg(highest_usn) = last_processed_usn THEN now()
        WHEN progress_at IS NULL OR last_poll_at IS NULL
          OR last_poll_at < now() - interval '2 minutes' THEN now()
        ELSE progress_at
    END
WHERE domain_id = sqlc.arg(domain_id);

-- name: InsertPollGap :execrows
-- Run just before the cursor moves. Records a gap if the poller had not been
-- caught up for longer than the threshold.
INSERT INTO PollGaps (domain_id, dc_invocation_id, started_at, ended_at, usn_from, usn_to)
SELECT d.domain_id, d.dc_invocation_id, d.last_success_at, now(),
       d.last_processed_usn + 1, sqlc.arg(new_cursor)::bigint
FROM Domains d
WHERE d.domain_id = sqlc.arg(domain_id)
  AND d.last_success_at IS NOT NULL
  AND sqlc.arg(new_cursor)::bigint > d.last_processed_usn
  AND now() - d.last_success_at > make_interval(secs => sqlc.arg(threshold_seconds)::float8);

-- name: GetPollerHealth :one
-- The most recently polled domain, with the number of objects that failed
-- to process in the last 24 hours. While a full sync runs, the cursor is 0
-- and synced_objects counts the objects it has been through: their USNs are
-- cleared when it starts.
SELECT d.domain_name, d.domain_controller, d.last_processed_usn, d.highest_usn,
       d.last_poll_at, d.last_success_at, d.progress_at,
       (CASE WHEN d.last_processed_usn = 0 THEN
           (SELECT count(*) FROM Objects o
            WHERE o.domain_id = d.domain_id AND o.last_processed_usn IS NOT NULL)
       ELSE 0 END)::bigint AS synced_objects,
       (SELECT count(*) FROM PollFailures f
        WHERE f.domain_id = d.domain_id AND f.occurred_at > now() - interval '24 hours') AS recent_failures
FROM Domains d
ORDER BY d.last_poll_at DESC NULLS LAST
LIMIT 1;
