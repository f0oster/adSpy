-- Trigram matching makes substring searches on distinguished names fast.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE Domains (
    domain_id UUID PRIMARY KEY,
    domain_name VARCHAR(255) NOT NULL,
    domain_controller VARCHAR NOT NULL,
    -- Invocation ID of the domain controller the USNs below belong to. It
    -- changes when the domain controller is restored from a backup.
    dc_invocation_id UUID,
    last_processed_usn BIGINT NOT NULL DEFAULT 0,
    highest_usn BIGINT NOT NULL DEFAULT 0,
    -- When the poller last reached the domain controller.
    last_poll_at TIMESTAMPTZ,
    -- When the poller was last fully caught up.
    last_success_at TIMESTAMPTZ,
    -- When the poller last stored a page of objects or was caught up. If it
    -- is behind and this does not move, the poller is stuck.
    progress_at TIMESTAMPTZ
);

-- The search bases that have been read in full and followed up to
-- Domains.last_processed_usn. One that is not listed here is read from the
-- start, and the objects found in it are recorded as existing state.
CREATE TABLE SyncedNamingContexts (
    domain_id UUID NOT NULL REFERENCES Domains(domain_id),
    naming_context TEXT NOT NULL,
    PRIMARY KEY (domain_id, naming_context)
);

CREATE TABLE Objects (
    object_id UUID PRIMARY KEY,
    object_type VARCHAR(255) NOT NULL,
    distinguishedName TEXT NOT NULL,
    -- The naming context (directory partition) the object was last read from.
    naming_context TEXT NOT NULL DEFAULT '',
    -- uSNChanged of the object when it was last processed. Only comparable
    -- with USNs from the same domain controller; cleared on a resync.
    last_processed_usn BIGINT,
    current_version_id BIGINT,
    domain_id UUID NOT NULL REFERENCES Domains(domain_id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Set while the object is deleted. object_type and distinguishedName then
    -- keep what the object was called before it was deleted.
    deleted_at TIMESTAMPTZ
);

-- One row per recorded state of an object. version_id orders versions; the
-- USN is kept as metadata because it is local to one domain controller.
CREATE TABLE ObjectVersions (
    version_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    object_id UUID NOT NULL REFERENCES Objects(object_id),
    usn_changed BIGINT NOT NULL,
    dc_invocation_id UUID,
    change_type VARCHAR(16) NOT NULL
        CHECK (change_type IN ('baseline', 'created', 'modified', 'moved', 'deleted', 'restored')),
    -- When the poller saw this state.
    observed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- The object's whenChanged attribute, as reported by the domain controller.
    when_changed TIMESTAMPTZ,
    attributes_snapshot JSONB NOT NULL,
    modified_by VARCHAR(255)
);

-- Attribute Schema Registry
CREATE TABLE AttributeSchemas (
    object_guid UUID PRIMARY KEY,
    domain_id UUID NOT NULL REFERENCES Domains(domain_id),
    ldap_display_name VARCHAR(255) NOT NULL,
    attribute_name VARCHAR(255) NOT NULL,
    attribute_id VARCHAR(255) NOT NULL,
    attribute_syntax VARCHAR(255) NOT NULL,
    om_syntax VARCHAR(50) NOT NULL,
    syntax_name VARCHAR(255),
    is_single_valued BOOLEAN NOT NULL DEFAULT false
);

-- One row per attribute that differs between a version and the one before.
-- Single-valued attributes record old_value and new_value. Multi-valued
-- attributes record the values added and removed instead.
CREATE TABLE AttributeChanges (
    version_id BIGINT NOT NULL REFERENCES ObjectVersions(version_id) ON DELETE CASCADE,
    attribute_schema_id UUID NOT NULL REFERENCES AttributeSchemas(object_guid),
    old_value JSONB,
    new_value JSONB,
    added_values JSONB,
    removed_values JSONB,
    PRIMARY KEY (version_id, attribute_schema_id)
);

-- Objects that could not be processed during a poll. The poller records the
-- failure and moves on, so one bad object does not block the rest.
CREATE TABLE PollFailures (
    failure_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    domain_id UUID NOT NULL REFERENCES Domains(domain_id),
    object_id UUID,
    distinguishedName TEXT NOT NULL,
    usn_changed BIGINT,
    error TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Periods in which the poller was not keeping up: it was stopped, or could
-- not reach the domain controller or the database. Polling only sees the
-- latest state of an object, so several changes made to one object during
-- such a period are recorded as a single version. A version whose USN falls
-- in [usn_from, usn_to] of a gap on the same domain controller may therefore
-- combine more than one change.
CREATE TABLE PollGaps (
    gap_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    domain_id UUID NOT NULL REFERENCES Domains(domain_id),
    dc_invocation_id UUID,
    started_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ NOT NULL,
    usn_from BIGINT NOT NULL,
    usn_to BIGINT NOT NULL
);

-- Indexes
CREATE INDEX idx_objects_domain_id ON Objects(domain_id);
CREATE INDEX idx_objects_object_type ON Objects(object_type);
CREATE INDEX idx_objects_dn_trgm ON Objects USING gin (distinguishedName gin_trgm_ops);
CREATE INDEX idx_objects_dn_lower ON Objects (lower(distinguishedName));
CREATE INDEX idx_poll_gaps_usn ON PollGaps(dc_invocation_id, usn_from, usn_to);
CREATE INDEX idx_poll_failures_occurred_at ON PollFailures(occurred_at);
CREATE INDEX idx_object_versions_object ON ObjectVersions(object_id, version_id DESC);
CREATE INDEX idx_object_versions_observed_at ON ObjectVersions(observed_at);
CREATE INDEX idx_attribute_changes_schema_id ON AttributeChanges(attribute_schema_id);
CREATE UNIQUE INDEX idx_attribute_schemas_domain_ldap ON AttributeSchemas(domain_id, ldap_display_name);
