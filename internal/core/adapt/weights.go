package adapt

import (
	"os"
	"strconv"
)

// Env names that weight region and provider spread in the decision engine; 0 turns one off.
const (
	EnvRegionSpreadWeight   = "APP_PLACEMENT_REGION_SPREAD_WEIGHT"
	EnvProviderSpreadWeight = "APP_PLACEMENT_PROVIDER_SPREAD_WEIGHT"
)

const defaultSpreadWeight = 1

// spreadWeight reads one weight to send over the contract.
func spreadWeight(name string) int {
	// ref: 10d61e835bcb
	n, err := strconv.Atoi(os.Getenv(name))
	if err != nil || n < 0 {
		return defaultSpreadWeight
	}
	return n
}
