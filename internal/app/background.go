package app

import (
	"context"
	"time"
)

// startBackground launches periodic maintenance tasks (currently scheduled
// subscription refresh). It replaces any previous worker.
func (c *Core) startBackground() {
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	prev := c.bgCancel
	c.bgCancel = cancel
	c.mu.Unlock()
	if prev != nil {
		prev()
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.autoRefreshSubscriptions()
				NewRuleSetService(c).autoRefreshDue()
			}
		}
	}()
}

func (c *Core) stopBackground() {
	c.mu.Lock()
	cancel := c.bgCancel
	c.bgCancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// autoRefreshSubscriptions refreshes subscriptions that are due according to
// the subscriptionRefreshMinutes setting. It is a no-op when the interval is
// zero (disabled).
func (c *Core) autoRefreshSubscriptions() {
	svc := NewNodesService(c)
	if svc.refreshIntervalMinutes() <= 0 {
		return
	}
	results, err := svc.RefreshSubscriptions(true)
	if err != nil {
		if c.logs != nil {
			c.logs.app("error", "自动刷新订阅失败：%v", err)
		}
		return
	}
	if c.logs == nil {
		return
	}
	for _, r := range results {
		if r.OK {
			c.logs.app("info", "自动刷新订阅「%s」成功：%d 个节点", r.Name, r.NodeCount)
		} else {
			c.logs.app("warn", "自动刷新订阅「%s」失败：%s", r.Name, r.Error)
		}
	}
}
