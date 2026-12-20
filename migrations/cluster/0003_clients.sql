-- Register of the servers, version 3 (TimeVault 1.4.0): the clients on people's computers (docs/client-plan.md).
--
-- A client is timevault.exe on a person's computer. It backs up that computer to a server of the group, its host, and has a
-- schema of its own (tv_pc_<name>) that the host keeps for it, so it is a row of servers like a server. It holds no
-- database password: the host does everything in the database for it, reports for it, and checks its sign-in.
--
-- New columns of servers (a server keeps the defaults):
--   kind          'server' or 'client';
--   host          the name of the server that keeps the client (empty for a server);
--   owner         the employee ID of the person whose computer it is, owner_name the name shown for that person;
--   computer      the name of the computer as the client reports it;
--   machine       the SHA-256 (hex) of the id of the computer, so that a computer is one client and is recognised when it
--                 signs in again;
--   storage       where the content is: 'server' (a repository folder of the host for this client alone) or 'folder' (a shared
--                 folder or NAS that the client writes itself, storage_path);
--   used_bytes    the space the client uses, as the host last reported it.
--
-- The row of a client always reports read contract 2 or higher (CHECK below). Servers up to 1.3.0 know contract 1 only: they
-- show such a row as "version not compatible" and do not read its schema. With contract 1 they would show the files of a
-- person's computer to every administrator, against the rule that only the person sees them.
--
-- client_accounts are the accounts that an administrator allows to use a client, one by one, each with a limit of space for
-- all of its computers together. client_tokens are the sign-ins of the clients: only the SHA-256 of each is kept. Taking an
-- account out of client_accounts ends its sign-ins; taking a client out of servers ends the sign-ins of that client. Neither
-- touches the schema of the client or its content.
--
-- A host needs, besides what a server needs: INSERT on servers, UPDATE of the report columns and of computer, machine and
-- used_bytes, and SELECT, INSERT, UPDATE, DELETE on client_tokens; whoever allows accounts needs the same on client_accounts.

ALTER TABLE servers ADD COLUMN kind         text   NOT NULL DEFAULT 'server' CHECK (kind IN ('server', 'client'));
ALTER TABLE servers ADD COLUMN host         text   NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN owner        text   NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN owner_name   text   NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN computer     text   NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN machine      text   NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN storage      text   NOT NULL DEFAULT 'server' CHECK (storage IN ('server', 'folder'));
ALTER TABLE servers ADD COLUMN storage_path text   NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN used_bytes   bigint NOT NULL DEFAULT 0 CHECK (used_bytes >= 0);

ALTER TABLE servers ADD CONSTRAINT servers_client_ck CHECK (
    kind = 'server'
    OR (contract >= 2 AND host <> '' AND owner <> '' AND machine ~ '^[0-9a-f]{64}$'
        AND (storage = 'server') = (storage_path = '')));

CREATE UNIQUE INDEX servers_machine_uq ON servers (machine) WHERE kind = 'client';
CREATE INDEX servers_owner_idx ON servers (owner) WHERE kind = 'client';

CREATE TABLE client_accounts (
    owner       text        PRIMARY KEY CHECK (owner <> ''),
    owner_name  text        NOT NULL DEFAULT '',
    quota_bytes bigint      NOT NULL CHECK (quota_bytes > 0),
    allowed_at  timestamptz NOT NULL DEFAULT now(),
    allowed_by  text        NOT NULL DEFAULT ''
);

CREATE TABLE client_tokens (
    token_sha256 bytea       PRIMARY KEY CHECK (length(token_sha256) = 32),
    client       text        NOT NULL REFERENCES servers (name) ON UPDATE CASCADE ON DELETE CASCADE,
    owner        text        NOT NULL REFERENCES client_accounts (owner) ON DELETE CASCADE,
    computer     text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE INDEX client_tokens_client_idx ON client_tokens (client);
CREATE INDEX client_tokens_owner_idx ON client_tokens (owner);
