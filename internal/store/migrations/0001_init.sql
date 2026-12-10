-- All times are Unix milliseconds in UTC. JSON columns hold text.

CREATE TABLE profiles (
  id            TEXT PRIMARY KEY,
  label         TEXT NOT NULL,
  color         TEXT NOT NULL DEFAULT '',
  site_url      TEXT NOT NULL,
  rest_url      TEXT NOT NULL,
  site_name     TEXT NOT NULL DEFAULT '',
  timezone      TEXT NOT NULL DEFAULT '',
  gmt_offset    REAL NOT NULL DEFAULT 0,
  wp_version    TEXT NOT NULL DEFAULT '',
  has_companion INTEGER NOT NULL DEFAULT 0,
  user_json     TEXT NOT NULL DEFAULT '{}',
  username      TEXT NOT NULL,
  status        TEXT NOT NULL DEFAULT 'connected',
  created_at    INTEGER NOT NULL,
  last_used_at  INTEGER,
  last_sync_at  INTEGER,
  UNIQUE (site_url, username)
);

CREATE TABLE secrets (
  name       TEXT PRIMARY KEY,
  nonce      BLOB NOT NULL,
  ciphertext BLOB NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE media (
  id           TEXT PRIMARY KEY,
  profile_id   TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  wp_id        INTEGER NOT NULL DEFAULT 0,
  sha256       TEXT NOT NULL DEFAULT '',
  file_name    TEXT NOT NULL,
  mime         TEXT NOT NULL,
  width        INTEGER NOT NULL DEFAULT 0,
  height       INTEGER NOT NULL DEFAULT 0,
  size         INTEGER NOT NULL DEFAULT 0,
  alt_text     TEXT NOT NULL DEFAULT '',
  caption      TEXT NOT NULL DEFAULT '',
  credit       TEXT NOT NULL DEFAULT '',
  remote_url   TEXT NOT NULL DEFAULT '',
  upload_state TEXT NOT NULL DEFAULT 'local',
  created_at   INTEGER NOT NULL
);
CREATE INDEX media_profile ON media(profile_id, created_at DESC);
CREATE UNIQUE INDEX media_wp ON media(profile_id, wp_id) WHERE wp_id > 0;
CREATE INDEX media_hash ON media(profile_id, sha256);

-- seq is the posts_fts rowid. It must be declared: VACUUM may renumber implicit rowids.
-- doc and content stay last so that lists do not read through them to reach other columns.
CREATE TABLE posts (
  seq               INTEGER PRIMARY KEY,
  id                TEXT NOT NULL UNIQUE,
  profile_id        TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  wp_id             INTEGER NOT NULL DEFAULT 0,
  title             TEXT NOT NULL DEFAULT '',
  excerpt           TEXT NOT NULL DEFAULT '',
  slug              TEXT NOT NULL DEFAULT '',
  status            TEXT NOT NULL DEFAULT 'draft',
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
  sync_error        TEXT NOT NULL DEFAULT '',
  remote_modified   INTEGER,
  published_at      INTEGER,
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL,
  revision          INTEGER NOT NULL DEFAULT 1,
  doc               TEXT,
  content           TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX posts_wp ON posts(profile_id, wp_id) WHERE wp_id > 0;
CREATE INDEX posts_list ON posts(profile_id, status, updated_at DESC);
CREATE INDEX posts_recent ON posts(profile_id, updated_at DESC);
CREATE INDEX posts_due ON posts(scheduled_at) WHERE scheduled_at IS NOT NULL;

-- Kept in step by the store in the same transaction as posts; rowid is posts.seq.
-- All columns are plain text. Marks (M*) must be token characters, otherwise Hindi and
-- other Indic words are split at every vowel sign.
CREATE VIRTUAL TABLE posts_fts USING fts5(
  title, body, tags, tokenize = "unicode61 remove_diacritics 2 categories 'L* M* N* Co'"
);

CREATE TABLE post_versions (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  post_id    TEXT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
  title      TEXT NOT NULL,
  doc        TEXT,
  content    TEXT NOT NULL,
  reason     TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX post_versions_post ON post_versions(post_id, id DESC);

CREATE TABLE terms (
  profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  taxonomy   TEXT NOT NULL,
  wp_id      INTEGER NOT NULL,
  name       TEXT NOT NULL,
  slug       TEXT NOT NULL,
  parent_id  INTEGER NOT NULL DEFAULT 0,
  count      INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (profile_id, taxonomy, wp_id)
);

CREATE TABLE outbox (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id      TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  post_id         TEXT NOT NULL DEFAULT '',
  action          TEXT NOT NULL,
  payload         TEXT NOT NULL DEFAULT '{}',
  state           TEXT NOT NULL DEFAULT 'queued',
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL,
  last_error      TEXT NOT NULL DEFAULT '',
  created_at      INTEGER NOT NULL
);
CREATE INDEX outbox_due ON outbox(state, next_attempt_at);
CREATE INDEX outbox_post ON outbox(post_id, id);

CREATE TABLE review_notes (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  post_id    TEXT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
  wp_id      INTEGER NOT NULL DEFAULT 0,
  author     TEXT NOT NULL,
  body       TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX review_notes_post ON review_notes(post_id, id);

CREATE TABLE site_snapshots (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  kind       TEXT NOT NULL,
  data       TEXT NOT NULL,
  taken_at   INTEGER NOT NULL
);
CREATE INDEX site_snapshots_latest ON site_snapshots(profile_id, kind, taken_at DESC);

CREATE TABLE ai_runs (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  post_id       TEXT NOT NULL DEFAULT '',
  action        TEXT NOT NULL,
  model         TEXT NOT NULL,
  input_tokens  INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  cost_usd      REAL NOT NULL DEFAULT 0,
  created_at    INTEGER NOT NULL
);

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE activity_log (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id TEXT NOT NULL DEFAULT '',
  kind       TEXT NOT NULL,
  message    TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
