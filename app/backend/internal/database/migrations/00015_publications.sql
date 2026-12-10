-- +goose Up
CREATE TYPE publication_phase AS ENUM ('staging', 'prepared', 'committed');
CREATE TABLE file_publications (
    id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    root_folder_id integer NOT NULL REFERENCES root_folders(id),
    phase publication_phase NOT NULL DEFAULT 'staging',
    manifest text NOT NULL
);
CREATE INDEX file_publications_root ON file_publications(root_folder_id);
