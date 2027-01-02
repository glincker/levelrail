package statuspage

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"sync"
	"time"
)

// ResponsePoint is one measured response time.
type ResponsePoint struct {
	At        time.Time
	LatencyMS int64
}

// ResponseSeries is one component's chart, labelled only with its public name.
type ResponseSeries struct {
	Name   string
	Points []ResponsePoint
}

const (
	chartWidth  = 600
	chartHeight = 80
	chartPad    = 4
)

type chartHTML struct {
	Name   string
	Points string
	Min    int64
	Max    int64
	Last   int64
}

var responseTemplate = sync.OnceValue(func() *template.Template {
	return template.Must(template.New("response").Parse(`<h2>Response time</h2>
{{range .}}<section class="card" aria-label="{{.Name}}"><div class="row"><span class="name">{{.Name}}</span><span class="meta">{{.Last}} ms</span></div>
<svg class="rt" viewBox="0 0 600 80" preserveAspectRatio="none" role="img" aria-label="{{.Name}} response time, {{.Min}} to {{.Max}} ms"><polyline points="{{.Points}}" fill="none" vector-effect="non-scaling-stroke"/></svg>
<div class="legend"><span>Low {{.Min}} ms</span><span>High {{.Max}} ms</span></div></section>
{{end}}`))
})

// RenderResponseCharts renders inline SVG line charts without any script.
// Series with fewer than two points are left out; nil means nothing to show.
func RenderResponseCharts(series []ResponseSeries) ([]byte, error) {
	// ref: eb5f14aecf63
	var charts []chartHTML
	for _, s := range series {
		if len(s.Points) < 2 {
			continue
		}
		charts = append(charts, buildChart(s))
	}
	if len(charts) == 0 {
		return nil, nil
	}
	var buf bytes.Buffer
	if err := responseTemplate().Execute(&buf, charts); err != nil {
		return nil, fmt.Errorf("statuspage: render response charts: %w", err)
	}
	return buf.Bytes(), nil
}

// buildChart scales points by time across and by latency up, from zero.
func buildChart(s ResponseSeries) chartHTML {
	c := chartHTML{Name: s.Name, Min: s.Points[0].LatencyMS, Last: s.Points[len(s.Points)-1].LatencyMS}
	for _, p := range s.Points {
		c.Min, c.Max = min(c.Min, p.LatencyMS), max(c.Max, p.LatencyMS)
	}
	first := s.Points[0].At
	span := s.Points[len(s.Points)-1].At.Sub(first)
	top := float64(max(c.Max, 1))
	coords := make([]string, len(s.Points))
	for i, p := range s.Points {
		x := float64(i) / float64(len(s.Points)-1)
		if span > 0 {
			x = float64(p.At.Sub(first)) / float64(span)
		}
		y := float64(chartHeight-chartPad) - float64(p.LatencyMS)/top*float64(chartHeight-2*chartPad)
		coords[i] = fmt.Sprintf("%.1f,%.1f", x*chartWidth, y)
	}
	c.Points = strings.Join(coords, " ")
	return c
}
