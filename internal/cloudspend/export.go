package cloudspend

import (
	"context"
	"net/http"
	"time"
)

// Exported forms of the helpers provider subpackages need, so a provider that
// pulls in a heavy dependency can live outside this package.

// Clock returns the configured clock reading in UTC.
func (c Config) Clock() time.Time { return c.now() }

// MaxPagesOrOne returns the page cap, at least one.
func (c Config) MaxPagesOrOne() int { return c.pages() }

// Period resolves the query window against now.
func (q SpendQuery) Period(now time.Time) (time.Time, time.Time) { return q.period(now) }

// HTTPClient builds the bounded client for one provider call.
func HTTPClient(cfg Config) *http.Client { return httpClient(cfg) }

// DoJSON sends one request and decodes the reply, keeping only status and type on failure.
func DoJSON(c *http.Client, req *http.Request, out any) (http.Header, error) {
	// ref: 0c40fd590e05
	return doJSON(c, req, out)
}

// GetRequest builds a GET request bound to ctx.
func GetRequest(ctx context.Context, url string) (*http.Request, error) { return get(ctx, url) }

// ParseTime parses an RFC3339 timestamp to UTC, or returns nil.
func ParseTime(s string) *time.Time { return parseTime(s) }

// MonthStart returns the UTC start of t's month.
func MonthStart(t time.Time) time.Time { return monthStart(t) }

// DayStart returns the UTC start of t's day.
func DayStart(t time.Time) time.Time { return dayStart(t) }

// NextMonth returns the UTC start of the month after t's.
func NextMonth(t time.Time) time.Time { return nextMonth(t) }

// FlattenLines turns a per-line sum map into sorted lines.
func FlattenLines(m map[Line]float64) []Line { return flattenLines(m) }

// NewReport starts an empty report for a window.
func NewReport(account string, p Provider, start, end time.Time, source string) SpendReport {
	return newReport(account, p, start, end, source)
}

// LinearForecasts projects each currency total to month end.
func LinearForecasts(p Provider, rep SpendReport, now time.Time) []SpendForecast {
	return linearForecast(p, rep, now)
}

// FirstForecast returns the first forecast, or ErrUnsupported when none.
func FirstForecast(fs []SpendForecast) (SpendForecast, error) { return firstForecast(fs) }
