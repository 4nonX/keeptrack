-- What was handed over to the import page of a site that takes changes no other way.
CREATE TABLE handoffs (
    service text NOT NULL REFERENCES connections ON DELETE CASCADE,
    list    text NOT NULL,
    item_id uuid NOT NULL REFERENCES items ON DELETE CASCADE,
    state   text NOT NULL,
    sent_at timestamptz NOT NULL,
    PRIMARY KEY (service, list, item_id)
);
CREATE INDEX handoffs_item_id ON handoffs (item_id);
