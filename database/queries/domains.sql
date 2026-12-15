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
UPDATE Domains SET last_processed_usn = sqlc.arg(last_processed_usn) WHERE domain_id = sqlc.arg(domain_id);

-- name: UpdateDomainHighestUSN :exec
UPDATE Domains SET highest_usn = sqlc.arg(highest_usn) WHERE domain_id = sqlc.arg(domain_id);
