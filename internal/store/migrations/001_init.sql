CREATE TABLE owner (
    id            integer PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    username      text NOT NULL,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE TABLE api_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE TABLE items (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind             text NOT NULL CHECK (kind IN ('anime', 'tv', 'movie', 'video', 'link')),
    kind_sure        boolean NOT NULL DEFAULT false,
    title            text NOT NULL,
    title_edited     boolean NOT NULL DEFAULT false,
    original_title   text NOT NULL DEFAULT '',
    status           text NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'watching', 'paused', 'completed', 'dropped')),
    favorite         boolean NOT NULL DEFAULT false,
    rating           integer CHECK (rating BETWEEN 1 AND 10),
    notes            text NOT NULL DEFAULT '',
    tags             text[] NOT NULL DEFAULT '{}',
    genres           text[] NOT NULL DEFAULT '{}',
    description      text NOT NULL DEFAULT '',
    year             integer NOT NULL DEFAULT 0,
    score            integer NOT NULL DEFAULT 0,
    cover            text NOT NULL DEFAULT '',
    cover_source     text NOT NULL DEFAULT '',
    cover_edited     boolean NOT NULL DEFAULT false,
    banner           text NOT NULL DEFAULT '',
    banner_source    text NOT NULL DEFAULT '',
    provider         text NOT NULL DEFAULT '',
    provider_id      text NOT NULL DEFAULT '',
    provider_url     text NOT NULL DEFAULT '',
    air_status       text NOT NULL DEFAULT '',
    runtime_minutes  integer NOT NULL DEFAULT 0,
    total_episodes   integer NOT NULL DEFAULT 0,
    aired_episodes   integer NOT NULL DEFAULT 0,
    next_airs_at     timestamptz,
    next_air_episode integer NOT NULL DEFAULT 0,
    -- The last episode seen to the end. Season 2, episode 0 means "season 1 is done".
    progress_season  integer NOT NULL DEFAULT 1,
    progress_episode integer NOT NULL DEFAULT 0,
    -- What was playing most recently, finished or not.
    current_season   integer NOT NULL DEFAULT 0,
    current_episode  integer NOT NULL DEFAULT 0,
    position_seconds integer NOT NULL DEFAULT 0,
    duration_seconds integer NOT NULL DEFAULT 0,
    -- The season the site reported when the item was added; anime databases need it.
    season_hint      integer NOT NULL DEFAULT 0,
    meta_state       text NOT NULL DEFAULT 'pending' CHECK (meta_state IN ('pending', 'matched', 'unmatched', 'none')),
    meta_error       text NOT NULL DEFAULT '',
    meta_attempts    integer NOT NULL DEFAULT 0,
    meta_due_at      timestamptz DEFAULT now(),
    art_due_at       timestamptz,
    art_attempts     integer NOT NULL DEFAULT 0,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    last_watched_at  timestamptz,
    completed_at     timestamptz
);
CREATE UNIQUE INDEX items_provider ON items (provider, provider_id) WHERE provider <> '';
CREATE INDEX items_meta_due ON items (meta_due_at) WHERE meta_due_at IS NOT NULL;

CREATE INDEX items_art_due ON items (art_due_at) WHERE art_due_at IS NOT NULL;

CREATE TABLE episodes (
    item_id uuid NOT NULL REFERENCES items ON DELETE CASCADE,
    season  integer NOT NULL,
    number  integer NOT NULL,
    name    text NOT NULL DEFAULT '',
    airs_at timestamptz,
    PRIMARY KEY (item_id, season, number)
);

-- One row per site an item is watched on, holding the latest page there.
CREATE TABLE links (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id    uuid NOT NULL REFERENCES items ON DELETE CASCADE,
    site       text NOT NULL,
    url        text NOT NULL,
    url_key    text NOT NULL,
    page_title text NOT NULL DEFAULT '',
    season     integer NOT NULL DEFAULT 0,
    episode    integer NOT NULL DEFAULT 0,
    visited_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, site)
);
CREATE INDEX links_url_key ON links (url_key);

-- How sites name an item, so the next visit is recognised at once.
CREATE TABLE aliases (
    title_key text NOT NULL,
    season    integer NOT NULL DEFAULT 0,
    item_id   uuid NOT NULL REFERENCES items ON DELETE CASCADE,
    PRIMARY KEY (title_key, season)
);

CREATE TABLE history (
    item_id          uuid NOT NULL REFERENCES items ON DELETE CASCADE,
    season           integer NOT NULL DEFAULT 0,
    episode          integer NOT NULL DEFAULT 0,
    site             text NOT NULL DEFAULT '',
    url              text NOT NULL DEFAULT '',
    position_seconds integer NOT NULL DEFAULT 0,
    duration_seconds integer NOT NULL DEFAULT 0,
    finished         boolean NOT NULL DEFAULT false,
    first_at         timestamptz NOT NULL DEFAULT now(),
    last_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (item_id, season, episode)
);
CREATE INDEX history_last_at ON history (last_at DESC);

CREATE TABLE site_rules (
    site             text PRIMARY KEY,
    title_selector   text NOT NULL DEFAULT '',
    season_selector  text NOT NULL DEFAULT '',
    episode_selector text NOT NULL DEFAULT '',
    updated_at       timestamptz NOT NULL DEFAULT now()
);
