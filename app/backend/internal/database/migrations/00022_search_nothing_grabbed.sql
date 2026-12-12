-- +goose Up
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'nothing_grabbed';
