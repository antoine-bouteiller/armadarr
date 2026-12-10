-- +goose Up
ALTER TABLE movies ADD COLUMN original_language_override language;
ALTER TABLE series ADD COLUMN original_language_override language;

-- +goose Down
ALTER TABLE series DROP COLUMN original_language_override;
ALTER TABLE movies DROP COLUMN original_language_override;
