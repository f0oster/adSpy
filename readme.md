# adSpy

**adSpy** is an open-source Active Directory change auditing tool written in Go. It is currently in early development, as such, it's **not intended or ready for production use**.

The tool monitors Active Directory for object-level changes, snapshots those changes, and stores them in a database for later analysis. It is designed to operate with *least-privilege* access and aims to be fully cross-platform, though testing so far has been limited to Windows.

## How It Works

- On the initial run, adSpy enumerates the domain and creates a versioned snapshot for each directory object.
- A polling loop issues an LDAP query for objects with an incremented **uSNChanged** value.  
  Microsoft overview: https://learn.microsoft.com/en-us/windows/win32/ad/polling-for-changes-using-usnchanged
- When an object changes, adSpy:
  - Detects and stores the specific attribute differences  
  - Stores a new object snapshot
  - Preserves all historical change units for that object

## Components

**Poller** (`cmd/poller`) - Connects to AD, polls for changes, and writes them to the database.

**Web** (`cmd/web`) - Frontend for viewing AD object diffs/change history. It also queries AD so that permission changes show account and attribute names rather than raw SIDs and GUIDs.

## Web Interface

- **Changes** is the start page: a feed of what changed, newest first, grouped by day. It can be filtered by object, attribute, object type, kind of change and time range, and it adds new changes as they arrive.
- **Objects** lists every object adSpy has recorded, with search and filters for object type and directory partition.
- **An object's page** shows its version history beside the selected version. Each kind of change is shown in the way that suits it:
  - single values as old and new
  - lists such as group members as what was added and removed
  - permissions as the access entries that were added, removed, modified or reordered, with the full list before and after available alongside
  - a first-seen, deleted or restored version with the object's attributes at that point
- Attributes the directory maintains itself, such as `uSNChanged`, `whenChanged` and the replication state of a partition, are recorded but kept in a collapsed section. Every version can also show all of its attributes, changed or not.
- The top bar shows whether the poller is keeping up. A banner appears when it has stopped, or when objects could not be recorded.

Every page has its own address, so a filtered feed, an object or a single version can be bookmarked or shared. `#/dn/<distinguished name>` goes to an object by name.

## Long-Term Goals

- Correlate changes back to the security principal that performed them

## Disclaimers

- adSpy is still in early development and has only been tested in lab environments.  
  Do *not* run this tool in a real production Active Directory environment.

## Installation

```bash
git clone https://github.com/f0oster/adSpy
cd adSpy

# Build the poller
go build -o adspy-poller ./cmd/poller

# Build the web server and frontend
cd web/frontend && bun install && bun run build && cd ../..
go build -o adspy-web ./cmd/web

# Run (in separate terminals) from the folder containing your .env file
./adspy-poller
./adspy-web
```

The first time you run the poller, pass `-reset-db` so it creates the database named in `DB_ADSPY_DSN` and its tables. Don't use the flag after that unless you want to start over, as it drops that database first.

## Configuration

adSpy is configured through a `.env` file in the directory you run it from, or through environment variables with the same names. You'll also need a PostgreSQL instance for it to write to.

Copy `.env.example` to `.env` and fill it in:

```env
LDAP_BASEDN="dc=example,dc=com"
LDAP_DCFQDN="dc01.example.com"
LDAP_USERNAME="svc-adspy@example.com"
LDAP_PASSWORD="password"
LDAP_PAGESIZE=1000
DB_MANAGEMENT_DSN=postgres://postgres:example@localhost:5432/postgres
DB_ADSPY_DSN=postgres://postgres:example@localhost:5432/adspy

# Optional
LDAP_KEYTAB_FILE="/path/to/svc-adspy.keytab"  # use a keytab instead of the password
LDAP_REALM="EXAMPLE.COM"                      # if it differs from the domain in LDAP_USERNAME
LDAP_TLS_CA_FILE="/path/to/ca.pem"            # CA that issued the DC's LDAPS certificate
LDAP_TLS_SKIP_VERIFY=false                    # skip certificate checks (lab use only)
LDAP_STARTTLS=false                           # use StartTLS on port 389 instead of LDAPS on 636
```

These settings are optional and shown with their defaults:

| Setting | Default | What it does |
| --- | --- | --- |
| `POLL_INTERVAL` | `5s` | Delay between poll cycles. |
| `LDAP_PAGESIZE` | `1000` | Objects fetched and stored per page. |
| `POLL_CONFIGURATION` | `true` | Also poll the Configuration partition (sites, services, and so on). |
| `POLL_SCHEMA` | `true` | Also poll the Schema partition. The attribute schema is reloaded when an attribute definition changes. |
| `POLL_DNS_ZONES` | `false` | Also poll the DNS application partitions. DNS records change often, so this is off by default. |
| `ATTRIBUTE_EXCLUDE` | empty | Comma-separated attributes to leave out of snapshots and diffs, for example `lastLogonTimestamp,logonCount`. |
| `DELETION_SWEEP_INTERVAL` | `15m` | How often to list the directory and look for objects that are gone. `0` turns it off. See [Deleted objects](#deleted-objects). |
| `RETENTION_DAYS` | `0` | Delete versions older than this many days. `0` keeps everything. The latest version of each object is always kept. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `STALE_AFTER` | `2m` | Web UI only. How long without a poll before the UI warns that the data may be out of date. |
| `WEB_LISTEN_ADDR` | `127.0.0.1:8080` | Web server only. The address it listens on. The `-addr` flag overrides it. |

The web UI has no login, and anyone who can reach it can read everything adSpy has recorded. By default only the machine it runs on can. `WEB_LISTEN_ADDR=:8080` listens on every network interface; only use it where you trust everyone who can connect.

### What gets recorded

- The poller follows one domain controller. It stores the last USN it processed together with the data, so it can be stopped and restarted without missing changes. If you point it at a different domain controller, or the domain controller is restored from a backup, it runs a full sync again.
- Polling sees the latest state of an object, not every change. If an object changes twice between two polls, adSpy records one version containing both changes. When the poller has been down for a while, the versions it records on catching up are marked in the object's history.
- The first sync records every object as a `baseline` version. Objects first seen afterwards are `created`. Later versions are `modified`, or `moved` when the distinguished name changed.
- If you monitor more of the directory later, by changing `LDAP_BASEDN` or a `POLL_` setting, the added part is read in full and the objects in it are recorded as `baseline` too. If you monitor less, the objects no longer covered keep their last state and history, but are not updated.
- A deleted object stays in adSpy with its history, marked as deleted. See [Deleted objects](#deleted-objects).
- An object that cannot be processed is written to the `PollFailures` table and skipped, so it does not hold up the rest. The web UI lists these under `#/failures` and links to the page when there are recent ones.

### Deleted objects

adSpy notices a deletion in one of two ways:

- **From the tombstone.** When the service account can read the Deleted Objects container (see [Service Account Permissions](#service-account-permissions)), the poll sees the object's tombstone and records a `deleted` version with the time it happened. This is the way to run adSpy.
- **By checking what is still there.** As a fallback, every `DELETION_SWEEP_INTERVAL` the poller lists the GUID of every object and marks the ones it knows but can no longer find. This catches objects whose tombstone was never seen, for example because `LDAP_BASEDN` is an OU and the tombstone sits outside it. The deletion time is then only known to within the interval, and an object moved out of `LDAP_BASEDN` looks the same as a deleted one.

A restored object is recorded as `restored`.

The poller logs a warning at startup when the service account cannot read the Deleted Objects container. To see exactly what the account can and cannot see, run the poller with `-check-deleted`. It only reads from the directory, prints a report and exits:

```bash
docker compose -f docker/docker-compose.yml run --rm --no-deps poller -check-deleted
```

### Health

The web server answers `GET /healthz` with 200 when it can reach the database, for container and load balancer checks. `GET /api/health` reports when the poller last ran and how far behind it is.

The web UI shows the same in its top bar, with a banner when there is something to know:

- **Initial sync running**, with the number of objects received so far. Changes are recorded once it has finished. The same is shown for the full sync after a change or restore of the domain controller.
- **Poller stalled**: the poller reaches the domain controller but has stored nothing for longer than `STALE_AFTER` although there is something to record, or the domain controller reports a lower USN than adSpy has already processed. The second can happen after a domain controller was rolled back in an unsupported way.
- **Poller silent**: nothing has been heard from the poller for longer than `STALE_AFTER`.

### Upgrading

There are no database migrations yet. After pulling a change to `database/schema.sql`, run the poller once with `-reset-db`. This deletes the recorded history.

The changes that added deletion tracking and the stalled status altered the schema, so a database created before them needs this.

### LDAP authentication

The poller and the web server both connect to the domain controller over LDAPS (port 636) and authenticate with Kerberos, using channel binding. You can supply either a password or a keytab for the service account.

If port 636 is not reachable, set `LDAP_STARTTLS=true`. adSpy then connects on port 389 and upgrades the connection to TLS before sending anything. The certificate checks and the Kerberos bind are the same. Unencrypted LDAP is not supported.

## Development

```bash
# Tests. The ones that need PostgreSQL are skipped unless this is set.
TEST_DATABASE_DSN=postgres://postgres:example@localhost:5432/postgres go test ./...

# After changing database/schema.sql or database/queries/*.sql
sqlc generate

# After changing an API response type in web/api
go run ./cmd/gen-types

# Frontend
cd web/frontend && bun install && bun run check && bun run test && bun run build
```

### Generating test changes

`scripts/Generate-TestChanges.ps1` makes many harmless changes to existing users in a lab directory, so there is something to look at. Run it on a domain controller, or anywhere with the ActiveDirectory PowerShell module:

```powershell
# See what it would change
.\Generate-TestChanges.ps1 -SearchBase 'OU=Staff,DC=example,DC=com' -WhatIf

# 20 rounds of 50 users, and membership changes on a test group
.\Generate-TestChanges.ps1 -SearchBase 'OU=Staff,DC=example,DC=com' -Rounds 20 -UsersPerRound 50 -Group 'adSpy Test Group'

# Put the original values back
.\Generate-TestChanges.ps1 -RevertFrom .\adspy-test-backup-<timestamp>.csv
```

It changes descriptive attributes only (description, title, department, company, office, telephone number) and skips protected accounts. The original values are saved to a CSV file before the first change.

## Running with Docker

For local development there's a Compose stack in `docker/` that runs PostgreSQL, the poller and the web UI together.

Copy `docker/.env.example` to `docker/.env`, fill in your settings, then start it:

```bash
docker compose -f docker/docker-compose.yml up --build
```

Once it's up, the web UI is at <http://localhost:8080> and PostgreSQL is available on `localhost:5432`.

Keytabs and CA certificates go in `docker/secrets/`, which the containers see as `/secrets`:

```env
LDAP_KEYTAB_FILE=/secrets/svc-adspy.keytab
```

To wipe the database and start fresh:

```bash
docker compose -f docker/docker-compose.yml down -v
```

### Development Docker images

Compose builds two images from `docker/Dockerfile`, one for the poller and one for the web server.

- The web image already includes the built frontend, so there's no separate frontend container.
- Both images are Alpine-based and run as a non-root user (`adspy`, UID 10001). Anything you put in `docker/secrets/` needs to be readable by that user.
- The containers need to be able to resolve the domain controller in DNS, and reach it on ports 88 (Kerberos) and 636 (LDAPS), or 389 with `LDAP_STARTTLS=true`.

These images are meant for local development and aren't published anywhere.

## Service Account Permissions

To monitor changes to objects in Active Directory, the service account needs read access to all of the objects that you intend to monitor for changes. By default, read permissions on most directory objects are already granted to `Authenticated Users` via membership to the `BUILTIN\Pre-Windows 2000 Compatible Access` security group. Some organizations rightfully choose to remove `Authenticated Users` from this group when hardening their environment to make directory reconnisaince and enumeration more challenging. In these cases, the simplest way to get up and running (and what I'd likely do) is to add the service account as a member of `BUILTIN\Pre-Windows 2000 Compatible Access` security group, but you should use your own judgement here - if appropriate, you can delegate more granular read permissions for the service account in line with your security posture.

adSpy tracks changes to an object's owner, group and permissions (DACL). It doesn't track audit rules (SACL), since reading those requires the "Manage auditing and security log" privilege on the domain controllers.

To detect object deletions in Active Directory, the service account needs read access to the Deleted Objects container. By default, only privileged users and groups hold permissions to query this container.

Per [Microsoft documentation](https://learn.microsoft.com/en-us/troubleshoot/windows-server/active-directory/non-administrators-view-deleted-object-container):

> To grant a user or service account access to view the Deleted Objects container:
>
> 1. Take ownership of the container:
>    ```
>    dsacls "CN=Deleted Objects,DC=YourDomain,DC=com" /takeownership
>    ```
>
> 2. Grant the user permissions:
>    ```
>    dsacls "CN=Deleted Objects,DC=YourDomain,DC=com" /g DOMAIN\Username:LCRP
>    ```
>
> The LIST CONTENTS and READ PROPERTY permissions let the user view the contents of the deleted objects container without making changes.

Replace `DC=YourDomain,DC=com` with your domain structure and `DOMAIN\Username` with your service account. Generally, it is a better practice to delegate permissions to security groups rather than users directly, so if you prefer to do that instead, that is a valid approach.
