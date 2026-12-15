-- name: InsertPollFailure :exec
INSERT INTO PollFailures (domain_id, object_id, distinguishedName, usn_changed, error)
VALUES (sqlc.arg(domain_id), sqlc.arg(object_id), sqlc.arg(distinguished_name), sqlc.arg(usn_changed), sqlc.arg(error));
