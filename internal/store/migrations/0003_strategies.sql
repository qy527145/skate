CREATE TABLE IF NOT EXISTS strategies (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  builtin    INTEGER NOT NULL DEFAULT 0,
  edited     INTEGER NOT NULL DEFAULT 0,
  based_on   TEXT NOT NULL DEFAULT '',
  position   INTEGER NOT NULL DEFAULT 0,
  data       TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS strategy_selections (
  strategy_id TEXT NOT NULL,
  group_id    TEXT NOT NULL,
  node_id     TEXT NOT NULL,
  PRIMARY KEY (strategy_id, group_id)
);
