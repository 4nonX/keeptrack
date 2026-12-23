-- Every viewing gets a row of its own, so that watching something again is counted.
ALTER TABLE history DROP CONSTRAINT history_pkey;
ALTER TABLE history ADD COLUMN id uuid PRIMARY KEY DEFAULT gen_random_uuid();
CREATE INDEX history_place ON history (item_id, season, episode, last_at DESC);

-- How often the whole title was watched again after the first time, and whether that is happening now.
ALTER TABLE items ADD COLUMN rewatches integer NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN rewatching boolean NOT NULL DEFAULT false;
-- When the newest round began. Viewings from before it stay as they are when progress goes back.
ALTER TABLE items ADD COLUMN round_since timestamptz;

-- Episodes such as 12.5 sit between two regular ones. Progress stays a whole number.
ALTER TABLE items ALTER COLUMN current_episode TYPE double precision;
ALTER TABLE links ALTER COLUMN episode TYPE double precision;
ALTER TABLE history ALTER COLUMN episode TYPE double precision;
-- With an episode, season 0 now means a special. Until now it meant that the season was unknown.
UPDATE links SET season = 1 WHERE season = 0 AND episode > 0;
UPDATE history SET season = 1 WHERE season = 0 AND episode > 0;
UPDATE items SET current_season = 1 WHERE current_season = 0 AND current_episode > 0;

-- Cuts of a film that the databases list as one title. Empty means the usual one.
ALTER TABLE items ADD COLUMN version text NOT NULL DEFAULT '';
DROP INDEX items_provider;
CREATE UNIQUE INDEX items_provider ON items (person_id, provider, provider_id, version) WHERE provider <> '';
ALTER TABLE aliases ADD COLUMN version text NOT NULL DEFAULT '';
ALTER TABLE aliases DROP CONSTRAINT aliases_pkey;
ALTER TABLE aliases ADD PRIMARY KEY (person_id, title_key, season, version);

-- True where the person said which version a page shows, whatever its title reads like.
ALTER TABLE links ADD COLUMN said boolean NOT NULL DEFAULT false;

-- The anime entry that follows this one on AniList. NULL means that nobody asked yet, and '' that there is none.
ALTER TABLE items ADD COLUMN sequel_id text;

-- Where a site counts episodes in another way than the databases: from from_episode on,
-- the site's number plus shift is the episode of to_season of the item.
CREATE TABLE numbering (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    person_id    uuid NOT NULL,
    site         text NOT NULL,
    title_key    text NOT NULL,
    season       integer NOT NULL, -- as the site says it, 0 when it doesn't
    from_episode integer NOT NULL,
    item_id      uuid NOT NULL,
    to_season    integer NOT NULL,
    shift        integer NOT NULL,
    UNIQUE (person_id, site, title_key, season, from_episode),
    FOREIGN KEY (person_id, item_id) REFERENCES items (person_id, id) ON DELETE CASCADE
);
CREATE INDEX numbering_item ON numbering (person_id, item_id);
