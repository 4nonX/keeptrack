-- Several people can share one server. Each has a login and a library of their own,
-- and everything that was here before belongs to the first one, who looks after the server.
ALTER TABLE owner RENAME TO people;
ALTER TABLE people DROP COLUMN id;
ALTER TABLE people ADD COLUMN id uuid PRIMARY KEY DEFAULT gen_random_uuid();
ALTER TABLE people ADD COLUMN is_owner boolean NOT NULL DEFAULT false;
UPDATE people SET is_owner = true;
CREATE UNIQUE INDEX people_owner ON people (is_owner) WHERE is_owner;
CREATE UNIQUE INDEX people_username ON people (lower(username));

ALTER TABLE sessions ADD COLUMN person_id uuid REFERENCES people ON DELETE CASCADE;
UPDATE sessions SET person_id = (SELECT id FROM people);
ALTER TABLE sessions ALTER COLUMN person_id SET NOT NULL;
CREATE INDEX sessions_person ON sessions (person_id);

ALTER TABLE api_tokens ADD COLUMN person_id uuid REFERENCES people ON DELETE CASCADE;
UPDATE api_tokens SET person_id = (SELECT id FROM people);
ALTER TABLE api_tokens ALTER COLUMN person_id SET NOT NULL;
CREATE INDEX api_tokens_person ON api_tokens (person_id);

ALTER TABLE items ADD COLUMN person_id uuid REFERENCES people ON DELETE CASCADE;
UPDATE items SET person_id = (SELECT id FROM people);
ALTER TABLE items ALTER COLUMN person_id SET NOT NULL;
-- Other tables refer to both columns, so that nothing can point at an item of somebody else.
ALTER TABLE items ADD CONSTRAINT items_person UNIQUE (person_id, id);
DROP INDEX items_provider;
CREATE UNIQUE INDEX items_provider ON items (person_id, provider, provider_id) WHERE provider <> '';
CREATE INDEX items_cover ON items (cover) WHERE cover <> '';
CREATE INDEX items_banner ON items (banner) WHERE banner <> '';

ALTER TABLE aliases ADD COLUMN person_id uuid;
UPDATE aliases SET person_id = (SELECT id FROM people);
ALTER TABLE aliases DROP CONSTRAINT aliases_pkey, DROP CONSTRAINT aliases_item_id_fkey;
ALTER TABLE aliases ADD PRIMARY KEY (person_id, title_key, season),
    ADD FOREIGN KEY (person_id, item_id) REFERENCES items (person_id, id) ON DELETE CASCADE;

ALTER TABLE site_rules ADD COLUMN person_id uuid REFERENCES people ON DELETE CASCADE;
UPDATE site_rules SET person_id = (SELECT id FROM people);
ALTER TABLE site_rules DROP CONSTRAINT site_rules_pkey;
ALTER TABLE site_rules ADD PRIMARY KEY (person_id, site);

ALTER TABLE look DROP COLUMN id;
ALTER TABLE look ADD COLUMN person_id uuid REFERENCES people ON DELETE CASCADE;
UPDATE look SET person_id = (SELECT id FROM people);
ALTER TABLE look ADD PRIMARY KEY (person_id);

ALTER TABLE sync_state DROP CONSTRAINT sync_state_service_fkey, DROP CONSTRAINT sync_state_pkey;
ALTER TABLE handoffs DROP CONSTRAINT handoffs_service_fkey, DROP CONSTRAINT handoffs_item_id_fkey, DROP CONSTRAINT handoffs_pkey;

ALTER TABLE connections ADD COLUMN person_id uuid REFERENCES people ON DELETE CASCADE;
UPDATE connections SET person_id = (SELECT id FROM people);
ALTER TABLE connections DROP CONSTRAINT connections_pkey;
ALTER TABLE connections ADD PRIMARY KEY (person_id, service);

ALTER TABLE sync_state ADD COLUMN person_id uuid;
UPDATE sync_state SET person_id = (SELECT id FROM people);
ALTER TABLE sync_state ADD PRIMARY KEY (person_id, service, remote_key),
    ADD FOREIGN KEY (person_id, service) REFERENCES connections ON DELETE CASCADE;

ALTER TABLE handoffs ADD COLUMN person_id uuid;
UPDATE handoffs SET person_id = (SELECT id FROM people);
ALTER TABLE handoffs ADD PRIMARY KEY (person_id, service, list, item_id),
    ADD FOREIGN KEY (person_id, service) REFERENCES connections ON DELETE CASCADE,
    ADD FOREIGN KEY (person_id, item_id) REFERENCES items (person_id, id) ON DELETE CASCADE;
