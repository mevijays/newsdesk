-- Milestone 3: review notes travel through the companion plugin, AI runs keep
-- their time and outcome, and snapshots keep only the newest copy per kind.
ALTER TABLE review_notes ADD COLUMN remote_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE review_notes ADD COLUMN author_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE review_notes ADD COLUMN kind TEXT NOT NULL DEFAULT 'note';
CREATE UNIQUE INDEX review_notes_remote ON review_notes(post_id, remote_id) WHERE remote_id > 0;
CREATE INDEX review_notes_unsent ON review_notes(remote_id, id) WHERE remote_id = 0;

ALTER TABLE ai_runs ADD COLUMN millis INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ai_runs ADD COLUMN error TEXT NOT NULL DEFAULT '';
CREATE INDEX ai_runs_time ON ai_runs(created_at);

DELETE FROM site_snapshots WHERE id NOT IN (SELECT max(id) FROM site_snapshots GROUP BY profile_id, kind);
DROP INDEX site_snapshots_latest;
CREATE UNIQUE INDEX site_snapshots_kind ON site_snapshots(profile_id, kind);
