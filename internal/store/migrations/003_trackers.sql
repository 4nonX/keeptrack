ALTER TABLE items DROP CONSTRAINT items_kind_check;
ALTER TABLE items ADD CONSTRAINT items_kind_check CHECK (kind IN ('anime', 'tv', 'movie', 'book', 'video', 'link'));

-- What other services call an item, for example {"imdb": "tt0133093", "mal": "52991"}.
ALTER TABLE items ADD COLUMN ids jsonb NOT NULL DEFAULT '{}';
CREATE INDEX items_ids ON items USING gin (ids);
-- One more lookup fills them in for what is already here.
UPDATE items SET meta_due_at = now() WHERE provider IN ('anilist', 'tvmaze', 'cinemeta', 'tmdb');

-- Accounts and profiles on other services. Tokens stay on this server and are left out of backups.
CREATE TABLE connections (
    service       text PRIMARY KEY CHECK (service IN ('anilist', 'myanimelist', 'trakt', 'simkl', 'letterboxd', 'goodreads')),
    state         text NOT NULL CHECK (state IN ('pending', 'active', 'expired')),
    account       text NOT NULL DEFAULT '',
    push          boolean NOT NULL DEFAULT false,
    app           jsonb NOT NULL DEFAULT '{}',
    tokens        jsonb NOT NULL DEFAULT '{}',
    pending       jsonb NOT NULL DEFAULT '{}',
    -- What the service said it had last changed, so that an idle account is not read again.
    cursor        text NOT NULL DEFAULT '',
    next_pull_at  timestamptz,
    pushed_at     timestamptz,
    failures      integer NOT NULL DEFAULT 0,
    last_sync_at  timestamptz,
    last_error    text NOT NULL DEFAULT '',
    received      integer NOT NULL DEFAULT 0,
    sent          integer NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- What both sides said when they last agreed. A row without an item belongs to
-- something that was deleted here, so it does not come back.
CREATE TABLE sync_state (
    service    text NOT NULL REFERENCES connections ON DELETE CASCADE,
    remote_key text NOT NULL,
    item_id    uuid REFERENCES items ON DELETE SET NULL,
    local      jsonb,
    remote     jsonb,
    -- The title's kind and ids, to recognise it when it is added here again.
    ids        jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (service, remote_key)
);
CREATE UNIQUE INDEX sync_state_item ON sync_state (service, item_id) WHERE item_id IS NOT NULL;
CREATE INDEX sync_state_item_id ON sync_state (item_id);
