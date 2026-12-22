-- How the person wants the web app to look, shared by all their devices.
CREATE TABLE look (
    id   integer PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    data jsonb NOT NULL
);
