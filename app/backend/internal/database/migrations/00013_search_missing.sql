-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'grabbing.search_missing';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'grabbing.search_missing';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'release_pattern_timeout';
