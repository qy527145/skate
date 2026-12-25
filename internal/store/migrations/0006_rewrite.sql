CREATE TABLE IF NOT EXISTS rewrite_rules (
  id         TEXT PRIMARY KEY,
  position   INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1,
  data       TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_rewrite_rules_position ON rewrite_rules(position, id);
