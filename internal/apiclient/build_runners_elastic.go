package apiclient

import "context"

// ElasticPreview is the GET /api/v1/builds/runners/elastic/preview response.
type ElasticPreview struct {
	Enabled  bool `json:"enabled"`
	Settings struct {
		DryRun                    bool     `json:"dry_run"`
		MaxRunners                int      `json:"max_runners"`
		MaxMonthlyUSD             int      `json:"max_monthly_usd"`
		IdleTTLSeconds            int      `json:"idle_ttl_seconds"`
		MaxWaitSeconds            int      `json:"max_wait_seconds"`
		QueueWaitThresholdSeconds int      `json:"queue_wait_threshold_seconds"`
		AllowedRegions            []string `json:"allowed_regions"`
		AllowedSizes              []string `json:"allowed_sizes"`
		AccountID                 string   `json:"account_id"`
	} `json:"settings"`
	Demands []struct {
		App  string `json:"app"`
		Arch string `json:"arch"`
		Kind string `json:"kind"`
	} `json:"demands"`
	Provisions []struct {
		Arch       string   `json:"arch"`
		Size       string   `json:"size"`
		Region     string   `json:"region"`
		AccountID  string   `json:"account_id"`
		Kind       string   `json:"kind"`
		Apps       []string `json:"apps"`
		MonthlyUSD float64  `json:"monthly_usd"`
	} `json:"provisions"`
	Destroys []struct {
		RunnerID    string `json:"runner_id"`
		Arch        string `json:"arch"`
		IdleSeconds int64  `json:"idle_seconds"`
		Reason      string `json:"reason"`
	} `json:"destroys"`
	Refusals []struct {
		Arch   string `json:"arch"`
		Code   string `json:"code"`
		Reason string `json:"reason"`
	} `json:"refusals"`
}

// GetElasticRunnersPreview calls GET /api/v1/builds/runners/elastic/preview.
func (c *Client) GetElasticRunnersPreview(ctx context.Context) (ElasticPreview, error) {
	return getJSON[ElasticPreview](ctx, c, "/api/v1/builds/runners/elastic/preview")
}
