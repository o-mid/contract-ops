-- +goose Up
-- Connection and sync events belong to one workspace. Demo fixtures leave
-- workspace_id null so the public feed can keep showing them.
ALTER TABLE activity_events
    ADD COLUMN workspace_id text REFERENCES workspaces (id);

UPDATE activity_events e
SET workspace_id = c.workspace_id
FROM connections c
WHERE e.connection_id = c.id
  AND e.workspace_id IS NULL;

CREATE INDEX activity_events_workspace_idx
    ON activity_events (workspace_id, occurred_at DESC, id DESC)
    WHERE workspace_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS activity_events_workspace_idx;
ALTER TABLE activity_events DROP COLUMN IF EXISTS workspace_id;
