-- The table is rebuilt so that the long text columns stay last, see 0001.
-- sync_error (text) becomes sync_issue (JSON); nothing wrote it before this version.
CREATE TABLE posts_new (
  seq               INTEGER PRIMARY KEY,
  id                TEXT NOT NULL UNIQUE,
  profile_id        TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  wp_id             INTEGER NOT NULL DEFAULT 0,
  title             TEXT NOT NULL DEFAULT '',
  excerpt           TEXT NOT NULL DEFAULT '',
  slug              TEXT NOT NULL DEFAULT '',
  status            TEXT NOT NULL DEFAULT 'draft',
  remote_status     TEXT NOT NULL DEFAULT '',
  scheduled_at      INTEGER,
  author_id         INTEGER NOT NULL DEFAULT 0,
  author_name       TEXT NOT NULL DEFAULT '',
  featured_media_id TEXT NOT NULL DEFAULT '',
  categories        TEXT NOT NULL DEFAULT '[]',
  tags              TEXT NOT NULL DEFAULT '[]',
  format            TEXT NOT NULL DEFAULT 'standard',
  sticky            INTEGER NOT NULL DEFAULT 0,
  meta              TEXT NOT NULL DEFAULT '{}',
  link              TEXT NOT NULL DEFAULT '',
  word_count        INTEGER NOT NULL DEFAULT 0,
  sync_state        TEXT NOT NULL DEFAULT 'local',
  sync_issue        TEXT NOT NULL DEFAULT 'null',
  remote_modified   INTEGER,
  published_at      INTEGER,
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL,
  revision          INTEGER NOT NULL DEFAULT 1,
  doc               TEXT,
  content           TEXT NOT NULL DEFAULT '',
  remote_base       TEXT NOT NULL DEFAULT 'null',
  remote_theirs     TEXT NOT NULL DEFAULT 'null'
);
INSERT INTO posts_new (seq, id, profile_id, wp_id, title, excerpt, slug, status, scheduled_at, author_id, author_name,
    featured_media_id, categories, tags, format, sticky, meta, link, word_count, sync_state, remote_modified,
    published_at, created_at, updated_at, revision, doc, content)
  SELECT seq, id, profile_id, wp_id, title, excerpt, slug, status, scheduled_at, author_id, author_name,
    featured_media_id, categories, tags, format, sticky, meta, link, word_count, sync_state, remote_modified,
    published_at, created_at, updated_at, revision, doc, content
  FROM posts;
DROP TABLE posts;
ALTER TABLE posts_new RENAME TO posts;
CREATE UNIQUE INDEX posts_wp ON posts(profile_id, wp_id) WHERE wp_id > 0;
CREATE INDEX posts_list ON posts(profile_id, status, updated_at DESC);
CREATE INDEX posts_recent ON posts(profile_id, updated_at DESC);
CREATE INDEX posts_sync ON posts(profile_id, sync_state);
CREATE INDEX posts_due ON posts(scheduled_at) WHERE scheduled_at IS NOT NULL;
CREATE INDEX posts_featured ON posts(featured_media_id) WHERE featured_media_id <> '';
