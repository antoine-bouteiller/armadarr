-- +goose Up
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'naming_key_missing';
