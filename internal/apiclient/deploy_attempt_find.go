package apiclient

import "context"

// FindDeployAttempt returns the newest attempt match accepts, reading older
// pages only when newer ones hold none, up to the history page cap.
func (c *Client) FindDeployAttempt(ctx context.Context, name string, match func(DeployAttemptResource) bool) (DeployAttemptResource, bool, error) {
	f := DeployAttemptFilter{Limit: deployAttemptPageSize}
	for range deployAttemptMaxPages() {
		page, next, err := c.ListDeployAttemptsPage(ctx, name, f)
		if err != nil {
			return DeployAttemptResource{}, false, err
		}
		for _, a := range page {
			if match(a) {
				return a, true, nil
			}
		}
		if next == "" {
			break
		}
		f.Cursor = next
	}
	return DeployAttemptResource{}, false, nil
}
