ALTER TABLE subscriptions ADD COLUMN refresh_minutes INTEGER NOT NULL DEFAULT 0;

-- Carry a previously configured global interval over to every subscription
-- that exists at migration time, then retire the global setting.
UPDATE subscriptions
SET refresh_minutes = CAST((SELECT value FROM settings WHERE key = 'subscriptionRefreshMinutes') AS INTEGER)
WHERE EXISTS (SELECT 1 FROM settings WHERE key = 'subscriptionRefreshMinutes')
  AND COALESCE(CAST((SELECT value FROM settings WHERE key = 'subscriptionRefreshMinutes') AS INTEGER), 0) > 0;

DELETE FROM settings WHERE key = 'subscriptionRefreshMinutes';
