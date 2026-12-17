CREATE TABLE IF NOT EXISTS subscriptions (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  url        TEXT NOT NULL,
  enabled    INTEGER NOT NULL DEFAULT 1,
  user_agent TEXT NOT NULL DEFAULT '',
  use_proxy  INTEGER NOT NULL DEFAULT 0,
  info       TEXT NOT NULL DEFAULT '{}',
  updated_at INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS nodes (
  id              TEXT PRIMARY KEY,
  subscription_id TEXT NOT NULL DEFAULT '',
  fingerprint     TEXT NOT NULL,
  name            TEXT NOT NULL,
  protocol        TEXT NOT NULL,
  server          TEXT NOT NULL,
  port            INTEGER NOT NULL,
  enabled         INTEGER NOT NULL DEFAULT 1,
  data            TEXT NOT NULL,
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_nodes_sub ON nodes(subscription_id);
CREATE INDEX IF NOT EXISTS idx_nodes_fp ON nodes(fingerprint);

CREATE TABLE IF NOT EXISTS node_results (
  node_id    TEXT NOT NULL,
  kind       TEXT NOT NULL,
  value      REAL NOT NULL DEFAULT 0,
  error      TEXT NOT NULL DEFAULT '',
  tested_at  INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (node_id, kind),
  FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE
);
