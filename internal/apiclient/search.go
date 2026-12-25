package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// SearchActionInfo is what runs a search action hit.
type SearchActionInfo struct {
	ID      string `json:"id"`
	Ability string `json:"ability"`
	Confirm bool   `json:"confirm"`
	// CLI is the command that does the same, without the program name.
	CLI string `json:"cli,omitempty"`
	// MCPTool is the exact MCP tool to call, MCPArgs its filled-in arguments
	// and MCPNeeds the inputs the caller must still supply.
	MCPTool  string            `json:"mcp_tool,omitempty"`
	MCPArgs  map[string]string `json:"mcp_args,omitempty"`
	MCPNeeds []string          `json:"mcp_needs,omitempty"`
}

// SearchSpan is a half-open range of code points in a hit's title.
type SearchSpan struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// SearchHit is one unified search result.
type SearchHit struct {
	Ref        string            `json:"ref"`
	Kind       string            `json:"kind"`
	Title      string            `json:"title"`
	Subtitle   string            `json:"subtitle,omitempty"`
	AppName    string            `json:"app_name,omitempty"`
	Env        string            `json:"env,omitempty"`
	NodeName   string            `json:"node_name,omitempty"`
	Tags       []string          `json:"tags,omitempty"`
	Href       string            `json:"href,omitempty"`
	TitleSpans []SearchSpan      `json:"title_spans,omitempty"`
	Score      float64           `json:"score"`
	Action     *SearchActionInfo `json:"action,omitempty"`
}

// SearchAlternative is one way out of a query that matched nothing; Type is closest, fewer_words or logs.
type SearchAlternative struct {
	Type  string `json:"type"`
	Query string `json:"query"`
}

// SearchResponse is a page of hits.
type SearchResponse struct {
	Hits       []SearchHit `json:"hits"`
	NextCursor string      `json:"next_cursor,omitempty"`
	Total      int         `json:"total"`
	// Interpretation is set when the server read the query as more than plain words.
	Interpretation *SearchInterpretation `json:"interpretation,omitempty"`
	// Alternatives are sent only when nothing matched.
	Alternatives []SearchAlternative `json:"alternatives,omitempty"`
}

// SearchInterpretation is how the server understood a query.
type SearchInterpretation struct {
	Verb       string    `json:"verb,omitempty"`
	ObjectKind string    `json:"object_kind,omitempty"`
	Object     string    `json:"object,omitempty"`
	State      string    `json:"state,omitempty"`
	Since      time.Time `json:"since,omitzero"`
	Until      time.Time `json:"until,omitzero"`
	// IntentRef is the ref of the leading hit when the query mapped to one action or page.
	IntentRef string `json:"intent_ref,omitempty"`
	// Context is the page hint, set only when it supplied the target.
	Context string       `json:"context,omitempty"`
	Parts   []SearchPart `json:"parts"`
}

// SearchPart is one understood piece of a query; Without is the query with it removed.
type SearchPart struct {
	Type    string `json:"type"`
	Value   string `json:"value"`
	Without string `json:"without"`
}

// SearchParams is one search call; Locale and TZ (an IANA name) say how to read words and times.
// Context ("app:NAME" or "database:NAME") is the target of a query that names none.
type SearchParams struct {
	Q, Kind, Cursor, Locale, TZ string
	Limit                       int
	Context                     string
}

// SavedSearch is a stored query.
type SavedSearch struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Query     string    `json:"query"`
	CreatedAt time.Time `json:"created_at"`
}

// Search calls GET /api/v1/search.
func (c *Client) Search(ctx context.Context, q, kind string, limit int, cursor string) (SearchResponse, error) {
	return c.SearchWith(ctx, SearchParams{Q: q, Kind: kind, Limit: limit, Cursor: cursor})
}

// SearchWith calls GET /api/v1/search with every option.
func (c *Client) SearchWith(ctx context.Context, p SearchParams) (SearchResponse, error) {
	v := url.Values{"q": {p.Q}}
	for key, val := range map[string]string{"kind": p.Kind, "cursor": p.Cursor, "locale": p.Locale, "tz": p.TZ, "context": p.Context} {
		if val != "" {
			v.Set(key, val)
		}
	}
	if p.Limit > 0 {
		v.Set("limit", strconv.Itoa(p.Limit))
	}
	return getJSON[SearchResponse](ctx, c, "/api/v1/search?"+v.Encode())
}

// ListSavedSearches calls GET /api/v1/search/saved.
func (c *Client) ListSavedSearches(ctx context.Context) ([]SavedSearch, error) {
	var out struct {
		Saved []SavedSearch `json:"saved"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/search/saved", nil, &out)
	return out.Saved, err
}

// SaveSearch calls POST /api/v1/search/saved.
func (c *Client) SaveSearch(ctx context.Context, name, query string) (SavedSearch, error) {
	var out SavedSearch
	err := c.do(ctx, http.MethodPost, "/api/v1/search/saved", map[string]string{"name": name, "query": query}, &out)
	return out, err
}

// DeleteSavedSearch calls DELETE /api/v1/search/saved/{id}.
func (c *Client) DeleteSavedSearch(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/search/saved/"+url.PathEscape(id))
}
