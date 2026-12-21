-- Marks proxy groups that have already been given the default
-- subscription-info exclude rule; checked by ensureGroups.
CREATE TABLE IF NOT EXISTS migration_flags (
  key        TEXT PRIMARY KEY,
  applied_at INTEGER NOT NULL
);
