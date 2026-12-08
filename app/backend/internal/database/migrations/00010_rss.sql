-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'rss.sync';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'rss.sync';
