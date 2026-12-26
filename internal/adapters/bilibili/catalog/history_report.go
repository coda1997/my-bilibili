package catalog

import "context"

func (c *Client) ReportHistory(parent context.Context, aid, cid, seconds int64) error {
	if err := c.check(parent); err != nil {
		return err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	return c.scope.ReportHistory(ctx, aid, cid, seconds)
}
