-- Register of the servers, version 2 (TimeVault 1.2.0): what another server needs to call this one, so that the live view
-- and the search of a folder work in the pages of any server of the group (step 2 of docs/adr/0019-*.md).
--
--   api_url     the address at which the other servers call this one: the address of its pages, such as
--               http://10.0.0.5/tv (the Site setting cluster_url, or http://<server_host><base_path>). Empty: the
--               server cannot be called;
--   public_key  its Ed25519 public key, in base64. The private key is TIMEVAULT_CLUSTER_KEY in the .env file of that
--               server. Empty: the server has no key, so nothing it answers could be trusted and it is not called;
--   api         the number of the server-to-server API that the server answers (internal/cluster.PeerAPI); 0 when it
--               answers none (a version before 1.2.0, or no key or no address).
--
-- The server reports the three itself, with its other columns, each time it reports. The columns only add to version 1,
-- so a server of version 1.1.0 goes on reading and reporting as before.

ALTER TABLE servers ADD COLUMN api_url    text    NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN public_key text    NOT NULL DEFAULT '';
ALTER TABLE servers ADD COLUMN api        integer NOT NULL DEFAULT 0 CHECK (api >= 0);
