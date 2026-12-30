-- The pages of the web app in the order the person chose, with the ones they made themselves.
CREATE TABLE pages (
    person_id uuid PRIMARY KEY REFERENCES people ON DELETE CASCADE,
    data      jsonb NOT NULL
);
