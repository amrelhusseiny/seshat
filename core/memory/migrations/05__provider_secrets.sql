-- Memory database, schema version 6: encrypted provider credentials.
--
-- Provider credentials entered in the administrator interface are stored here,
-- encrypted with a key file that lives beside memory.db. The key is never in
-- this database, so a copied or backed-up database does not disclose a key.
CREATE TABLE provider_secret (
  kind TEXT NOT NULL PRIMARY KEY REFERENCES provider_config(kind) ON DELETE CASCADE,
  -- AES-256-GCM: nonce || ciphertext, with the role as additional data.
  ciphertext BLOB NOT NULL,
  updated_ts BIGINT NOT NULL
);
