-- +goose Up
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';

CREATE SCHEMA auth;

CREATE TABLE auth.tenant_invitations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    issuer_id text NOT NULL CHECK (btrim(issuer_id) <> ''),
    request_key text NOT NULL CHECK (btrim(request_key) <> ''),
    admin_email text NOT NULL CHECK (btrim(admin_email) <> ''),
    business_name text NOT NULL CHECK (btrim(business_name) <> ''),
    operation_country text NOT NULL CHECK (operation_country ~ '^[A-Z]{2}$'),
    registration_status text NOT NULL CHECK (registration_status IN ('registered', 'unregistered')),
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    UNIQUE (issuer_id, request_key)
);

-- +goose Down
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';

DROP TABLE auth.tenant_invitations;
DROP SCHEMA auth RESTRICT;
