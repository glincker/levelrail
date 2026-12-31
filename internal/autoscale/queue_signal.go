package autoscale

import (
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/queueview"
)

// IsQueueMetric reports whether the metric reads a job queue, as "queue:<database>/<queue>".
func IsQueueMetric(metric string) bool {
	// ref: 2700df40a8be
	return strings.HasPrefix(metric, queueview.RefPrefix)
}

func validQueueMetric(metric string) error {
	if _, ok := queueview.ParseRef(metric); !ok {
		return errors.New("a queue metric must look like queue:<database>/<queue>")
	}
	return nil
}
