-- +goose Up
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'downloads.import';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'transcode_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'import_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'not_an_upgrade';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'multi_episode_file';

ALTER TABLE activity_links ADD COLUMN inspected_episode_ids integer[],
    ADD CHECK (inspected_episode_ids IS NULL OR series_id IS NOT NULL);

CREATE TABLE import_assignments (
  client_id integer NOT NULL,
  item_id text NOT NULL,
  file text NOT NULL,
  episode_id integer REFERENCES episodes ON DELETE CASCADE,
  PRIMARY KEY (client_id, item_id, file),
  FOREIGN KEY (client_id, item_id) REFERENCES activity_links ON DELETE CASCADE ON UPDATE CASCADE
);
CREATE INDEX ON import_assignments (episode_id);

-- Match issue lifetime to the attribution, including deletes cascaded from the catalog.
-- A proven alias is an update, so its unresolved file issues move to the new queue key.
-- Keep the cleanup bound to the issues table even if the reporter's table name changes.
CREATE VIEW import_issue_scopes AS SELECT source, scope FROM issues;
-- +goose StatementBegin
CREATE FUNCTION sync_import_issue_scope() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    DELETE FROM import_issue_scopes WHERE source = 'downloads.import' AND scope = OLD.client_id || '/' || OLD.item_id;
  ELSIF NEW.item_id <> OLD.item_id THEN
    DELETE FROM import_issue_scopes WHERE source = 'downloads.import' AND scope = NEW.client_id || '/' || NEW.item_id;
    UPDATE import_issue_scopes SET scope = NEW.client_id || '/' || NEW.item_id
    WHERE source = 'downloads.import' AND scope = OLD.client_id || '/' || OLD.item_id;
  END IF;
  RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER sync_import_issue_scope AFTER DELETE OR UPDATE OF item_id ON activity_links
FOR EACH ROW EXECUTE FUNCTION sync_import_issue_scope();

-- The reporter keeps the row on a reason change. Decisions carry only the issue ID,
-- so give a new problem a new ID even when it affects the same file.
-- +goose StatementBegin
CREATE FUNCTION renew_import_issue_id() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.id := nextval(pg_get_serial_sequence(TG_RELID::regclass::text, 'id'));
  RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER renew_import_issue_id BEFORE UPDATE OF reason ON issues
FOR EACH ROW WHEN (OLD.source::text = 'downloads.import' AND OLD.reason IS DISTINCT FROM NEW.reason)
EXECUTE FUNCTION renew_import_issue_id();

-- +goose Down
DROP TRIGGER renew_import_issue_id ON issues;
DROP FUNCTION renew_import_issue_id();
DROP TRIGGER sync_import_issue_scope ON activity_links;
DROP FUNCTION sync_import_issue_scope();
DROP VIEW import_issue_scopes;
DELETE FROM issues WHERE source = 'downloads.import';
DROP TABLE import_assignments;
ALTER TABLE activity_links DROP COLUMN inspected_episode_ids;
