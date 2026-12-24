package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/staticroutes"
)

const (
	brokenLinkMaxPath  = 200
	brokenLinkMaxFiles = 20000

	brokenLinkSuggested  = "suggested"
	brokenLinkNoMatch    = "no_match"
	brokenLinkAmbiguous  = "ambiguous"
	brokenLinkCovered    = "covered"
	brokenLinkAnswers    = "answers_now"
	brokenLinkNoise      = "scanner_noise"
	brokenLinkUnusable   = "unusable"
	brokenLinkNotChecked = "not_checked"

	brokenLinksListed  = "listed"
	brokenLinksPlanned = "planned"
	brokenLinksAdded   = "added"
	brokenLinksNothing = "nothing_to_add"
	brokenLinksStopped = "stopped"
	brokenLinksUnclear = "unclear"
)

var brokenLinkNoiseParts = []string{"/wp-", "/.", ".php", "phpmyadmin", "xmlrpc", "/cgi-bin", "/administrator"}

type brokenLinkItem struct {
	Path       string   `json:"path"`
	Hits       int      `json:"hits"`
	State      string   `json:"state"`
	Target     string   `json:"target,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
	// raw is the path as visitors sent it, without query; only set values that passed validation reach a rule.
	raw string
}

type brokenLinksResult struct {
	Site   string `json:"site"`
	Window string `json:"window"`
	Status string `json:"status"`
	// Partial means the server's 404 list covers only part of the window.
	Partial bool                      `json:"partial"`
	Links   []brokenLinkItem          `json:"most_requested"`
	Plan    []staticroutes.UIRedirect `json:"redirects"`
	Message string                    `json:"message,omitempty"`
}

type brokenLinkTraffic struct {
	BrokenLinks []struct {
		Label string `json:"label"`
		Count int    `json:"count"`
	} `json:"broken_links"`
	TopPages []struct {
		Label string `json:"label"`
	} `json:"top_pages"`
	Partial bool `json:"partial"`
}

// brokenLinkCandidate is a page that may replace a broken address; urls are tried in order.
type brokenLinkCandidate struct {
	key  string
	urls []string
}

// brokenLinkError strips terminal escapes from server text and keeps the error's exit class.
type brokenLinkError struct{ err error }

func (e brokenLinkError) Error() string {
	// ref: 4ea961d81af7
	return sanitizeServerText(strings.ReplaceAll(e.err.Error(), "\n", ". "))
}
func (e brokenLinkError) Unwrap() error { return e.err }

func runPagesBrokenLinks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fset, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "pages broken-links", "print the result as JSON to stdout and nothing else", stderr)
	window := fset.String("window", "7d", "traffic window: 24h, 7d or 30d")
	dir := fset.String("dir", "", "local build folder to take targets from (default: the most visited pages)")
	fix := fset.Bool("fix", false, "add the suggested redirects in one save")
	permanent := fset.Bool("permanent", false, "use status 301, which browsers keep, instead of 302")
	dryRun := fset.Bool("dry-run", false, "show the plan and change nothing")
	yes := fset.Bool("yes", false, "add the redirects without asking")
	fset.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s pages broken-links <site> [--window 7d] [--dir ./dist] [--fix] [flags]\n\nLists the most requested broken addresses of a static site and suggests a page\nfor the clear matches. With --fix it adds those redirects in one save.\n\nFlags:\n", prog)
		fset.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fset, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	site, ok := requireOneArg(fset, stderr, prog, "pages broken-links", "site name")
	if !ok {
		return exitUsage
	}
	if *window != "24h" && *window != "7d" && *window != "30d" {
		_, _ = fmt.Fprintf(stderr, "%s: --window must be 24h, 7d or 30d\n", prog)
		return exitUsage
	}
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, brokenLinkError{err}) }
	var local []brokenLinkCandidate
	var files []string
	if *dir != "" {
		var err error
		if files, err = brokenLinkFiles(*dir); err != nil {
			return fail(newValidationError("read --dir: %v", err))
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	traffic, err := readBrokenLinkTraffic(ctx, client, site, *window)
	if err != nil {
		return fail(fmt.Errorf("read traffic of %q: %w", site, err))
	}
	rules, err := client.GetStaticSiteRules(ctx, site)
	if err != nil {
		return fail(fmt.Errorf("read redirects of %q: %w", site, err))
	}
	if *dir != "" {
		local = brokenLinkFileCandidates(files, rules.Options)
	} else {
		for _, p := range traffic.TopPages {
			local = append(local, brokenLinkCandidate{key: brokenLinkKey(p.Label), urls: []string{p.Label, strings.TrimSuffix(p.Label, "/") + "/"}})
		}
	}
	status := http.StatusFound
	if *permanent {
		status = http.StatusMovedPermanently
	}
	res := brokenLinksResult{Site: site, Window: *window, Status: brokenLinksListed, Partial: traffic.Partial, Links: []brokenLinkItem{}, Plan: []staticroutes.UIRedirect{}}
	planBrokenLinks(ctx, client, &res, traffic, rules, local, status)

	code := exitOK
	if slices.ContainsFunc(res.Links, func(i brokenLinkItem) bool { return i.State == brokenLinkNotChecked }) {
		code = exitCheckFailed
	}
	emit := func(code int) int {
		if c := writeScheduledTaskResult(stdout, stderr, of, res, func() { printBrokenLinks(stdout, res) }); c != exitOK {
			return c
		}
		return code
	}
	switch {
	case *dryRun:
		res.Status, res.Message = brokenLinksPlanned, "dry run, nothing was changed"
		return emit(code)
	case !*fix:
		return emit(code)
	case len(res.Plan) == 0:
		res.Status = brokenLinksNothing
		return emit(code)
	case !rules.Published:
		res.Status, res.Message = brokenLinksStopped, "this site was published before routing rules existed: deploy it again, then rerun"
		return emit(exitCheckFailed)
	}
	printBrokenLinks(stderr, res)
	if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Add %d public redirects with status %d", len(res.Plan), status), *yes, "--yes"); err != nil {
		return fail(err)
	}

	for _, r := range res.Plan {
		from, err := testBrokenLink(ctx, client, site, r.From)
		if err != nil {
			return fail(fmt.Errorf("check %s again, nothing was changed: %w", r.From, err))
		}
		to, err := testBrokenLink(ctx, client, site, r.To)
		if err != nil {
			return fail(fmt.Errorf("check %s again, nothing was changed: %w", r.To, err))
		}
		if from.Kind != staticroutes.KindNotFound || !brokenLinkServes(to, r.To) {
			res.Status, res.Message = brokenLinksStopped, "the site changed since the plan was made, nothing was changed: run the command again"
			return emit(exitCheckFailed)
		}
	}
	cur, err := client.GetStaticSiteRules(ctx, site)
	if err != nil {
		return fail(fmt.Errorf("read redirects again, nothing was changed: %w", err))
	}
	if !reflect.DeepEqual(cur.UI, rules.UI) || !reflect.DeepEqual(cur.Redirects, rules.Redirects) || cur.Options != rules.Options {
		res.Status, res.Message = brokenLinksStopped, "the redirects changed since the plan was made, nothing was changed: run the command again"
		return emit(exitCheckFailed)
	}
	body := apiclient.StaticSiteRulesBody{Redirects: append(slices.Clone(cur.UI.Redirects), res.Plan...), Headers: cur.UI.Headers}
	if _, err := client.PutStaticSiteRules(ctx, site, body); err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) && apiErr.StatusCode < http.StatusInternalServerError {
			return fail(fmt.Errorf("save redirects of %q, nothing was changed: %w", site, err))
		}
		after, readErr := client.GetStaticSiteRules(ctx, site)
		if readErr != nil || !brokenLinksLive(after, res.Plan) {
			res.Status = brokenLinksUnclear
			res.Message = sanitizeServerText(fmt.Sprintf("the save got no clear answer (%v) and the redirects are not confirmed live: check pages routes list before running this again", err))
			return emit(exitAPIError)
		}
	}
	res.Status = brokenLinksAdded
	return emit(code)
}

func readBrokenLinkTraffic(ctx context.Context, c *Client, site, window string) (brokenLinkTraffic, error) {
	var out brokenLinkTraffic
	raw, err := c.StaticSiteTraffic(ctx, site, window)
	if err != nil {
		return out, err
	}
	if _, ok := raw["broken_links"]; !ok {
		return out, newValidationError("this server does not report broken links, upgrade it first")
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(data, &out)
}

func testBrokenLink(ctx context.Context, c *Client, site, p string) (staticroutes.Decision, error) {
	return c.TestStaticRoutes(ctx, site, apiclient.StaticRoutesTestRequest{Method: http.MethodGet, Path: p})
}

// brokenLinkServes is true only when the address answers with its own file, not an SPA fallback or rewrite.
func brokenLinkServes(d staticroutes.Decision, url string) bool {
	rel := strings.Trim(url, "/")
	return d.Kind == staticroutes.KindServe && d.Status == http.StatusOK &&
		(d.File == rel || d.File == rel+".html" || d.File == path.Join(rel, "index.html"))
}

// planBrokenLinks fills res.Links and res.Plan. It only reads.
func planBrokenLinks(ctx context.Context, c *Client, res *brokenLinksResult, traffic brokenLinkTraffic, rules apiclient.StaticSiteRules, candidates []brokenLinkCandidate, status int) {
	existing := slices.Clone(rules.UI.Redirects)
	for _, r := range rules.Redirects {
		existing = append(existing, staticroutes.UIRedirect{From: r.From, To: r.To, Status: r.Status, Force: r.Force})
	}
	compiled, _, _ := staticroutes.CompileUI(existing, nil, staticroutes.DefaultLimits())
	var added []staticroutes.Rule
	for _, b := range traffic.BrokenLinks {
		p, _, _ := strings.Cut(b.Label, "?")
		p, _, _ = strings.Cut(p, "#")
		item := brokenLinkItem{Path: brokenLinkText(p), Hits: b.Count, raw: p}
		matches := func(r staticroutes.Rule) bool { return r.Pattern().Match(item.raw) != nil }
		switch {
		case brokenLinkIsNoise(p):
			item.State, item.Reason = brokenLinkNoise, "looks like a scan, not a link on your site"
		case !brokenLinkUsable(p):
			item.State, item.Reason = brokenLinkUnusable, "too long or holds characters a redirect rule cannot take"
		case slices.ContainsFunc(compiled, matches):
			item.State, item.Reason = brokenLinkCovered, "a redirect rule already covers it"
		case slices.ContainsFunc(added, matches):
			item.State, item.Reason = brokenLinkCovered, "covered by another redirect in this plan"
		case slices.ContainsFunc(compiled, func(r staticroutes.Rule) bool { return brokenLinkSame(r.To, item.raw) }):
			item.State, item.Reason = brokenLinkCovered, "a redirect leads here, so a second one would chain: change that rule instead"
		default:
			suggestBrokenLink(ctx, c, res.Site, &item, candidates)
		}
		if item.State == brokenLinkSuggested {
			r := staticroutes.UIRedirect{From: item.raw, To: item.Target, Status: status}
			ok, _, probs := staticroutes.CompileUI([]staticroutes.UIRedirect{r}, nil, staticroutes.DefaultLimits())
			if len(probs) > 0 {
				item.State, item.Target, item.Reason = brokenLinkUnusable, "", "the server would refuse this rule"
			} else {
				added = append(added, ok...)
				res.Plan = append(res.Plan, r)
			}
		}
		res.Links = append(res.Links, item)
	}
}

// suggestBrokenLink sets a target only for one clear match that the live site serves now.
func suggestBrokenLink(ctx context.Context, c *Client, site string, item *brokenLinkItem, candidates []brokenLinkCandidate) {
	notChecked := func(err error) {
		item.State, item.Target, item.Candidates = brokenLinkNotChecked, "", nil
		item.Reason = brokenLinkText(err.Error())
	}
	now, err := testBrokenLink(ctx, c, site, item.raw)
	if err != nil {
		notChecked(err)
		return
	}
	if now.Kind != staticroutes.KindNotFound {
		item.State, item.Reason = brokenLinkAnswers, "the live site answers this address now"
		return
	}
	key := brokenLinkKey(item.raw)
	tiers := []struct {
		reason string
		match  func(string) bool
	}{
		{"same address apart from case, .html or a trailing slash", func(k string) bool { return k == key }},
		{"same file name in another folder", func(k string) bool { return path.Base(k) == path.Base(key) }},
	}
	for _, tier := range tiers {
		var found []string
		for _, cand := range candidates {
			// The front page is never a target.
			if cand.key == "" || key == "" || !tier.match(cand.key) {
				continue
			}
			for _, u := range cand.urls {
				if !brokenLinkUsable(u) || u == item.raw || slices.Contains(found, u) {
					continue
				}
				d, err := testBrokenLink(ctx, c, site, u)
				if err != nil {
					notChecked(err)
					return
				}
				if brokenLinkServes(d, u) {
					found = append(found, u)
					break
				}
			}
		}
		switch {
		case len(found) == 1 && brokenLinkSame(found[0], item.raw):
			item.State, item.Reason = brokenLinkUnusable, "redirect rules ignore case and trailing slash, so publish the page at this address"
			return
		case len(found) == 1:
			item.State, item.Target, item.Reason = brokenLinkSuggested, found[0], tier.reason
			return
		case len(found) > 1:
			item.State, item.Candidates, item.Reason = brokenLinkAmbiguous, found, "more than one equally good page, none added"
			return
		}
	}
	item.State, item.Reason = brokenLinkNoMatch, "no page on the live site clearly matches"
}

func brokenLinkIsNoise(p string) bool {
	lower := strings.ToLower(p)
	if lower == "/admin" || strings.HasPrefix(lower, "/admin/") {
		return true
	}
	return slices.ContainsFunc(brokenLinkNoiseParts, func(part string) bool { return strings.Contains(lower, part) })
}

// brokenLinkUsable refuses what a rule would read as a pattern, a host or a placeholder.
func brokenLinkUsable(p string) bool {
	if len(p) < 2 || len(p) > brokenLinkMaxPath || p[0] != '/' || strings.Contains(p, "//") || strings.ContainsAny(p, "*:{}\\?# ") {
		return false
	}
	if c := path.Clean(p); c != p && c+"/" != p {
		return false
	}
	return strings.IndexFunc(p, func(r rune) bool { return !unicode.IsPrint(r) || r == unicode.ReplacementChar }) < 0
}

func brokenLinkText(s string) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, sanitizeServerText(s))
	if r := []rune(s); len(r) > brokenLinkMaxPath {
		return string(r[:brokenLinkMaxPath]) + "..."
	}
	return s
}

// brokenLinkKey folds case, trailing slash, index files and .html; the front page is "".
func brokenLinkKey(p string) string {
	k := strings.TrimRight(strings.ToLower(p), "/")
	for _, ext := range []string{".html", ".htm"} {
		k = strings.TrimSuffix(k, ext)
	}
	return strings.TrimSuffix(k, "/index")
}

func brokenLinkSame(a, b string) bool {
	a, _, _ = strings.Cut(a, "?")
	return strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(b, "/"))
}

// brokenLinkFiles lists the publishable files of a build folder, relative and slash separated.
func brokenLinkFiles(dir string) ([]string, error) {
	info, err := os.Stat(dir) //nolint:gosec // G703: the build folder the user passed on their own machine
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", dir)
	}
	var out []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error { //nolint:gosec // G703: the build folder the user passed on their own machine
		if err != nil {
			return err
		}
		if p != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Name() == "_redirects" || d.Name() == "_headers" || d.Name() == "404.html" {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if len(out) >= brokenLinkMaxFiles {
			return fmt.Errorf("more than %d files, point --dir at the build output", brokenLinkMaxFiles)
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out, err
}

// brokenLinkFileCandidates turns files into the addresses the site serves them at.
func brokenLinkFileCandidates(files []string, opt staticroutes.Options) []brokenLinkCandidate {
	out := make([]brokenLinkCandidate, 0, len(files))
	for _, f := range files {
		u := "/" + f
		switch {
		case path.Base(f) == "index.html":
			u = strings.TrimSuffix(u, "index.html")
			if opt.TrailingSlash == staticroutes.SlashRemove && u != "/" {
				u = strings.TrimSuffix(u, "/")
			}
		case opt.CleanURLs && strings.HasSuffix(u, ".html"):
			u = strings.TrimSuffix(u, ".html")
		}
		out = append(out, brokenLinkCandidate{key: brokenLinkKey("/" + f), urls: []string{u}})
	}
	return out
}

// brokenLinksLive is true when every planned rule is saved and in the live ruleset.
func brokenLinksLive(rules apiclient.StaticSiteRules, plan []staticroutes.UIRedirect) bool {
	for _, p := range plan {
		live := slices.ContainsFunc(rules.Redirects, func(r apiclient.StaticSiteRuleRow) bool { return r.From == p.From && r.To == p.To })
		if !live || !slices.Contains(rules.UI.Redirects, p) {
			return false
		}
	}
	return true
}

func printBrokenLinks(out io.Writer, res brokenLinksResult) {
	if len(res.Links) == 0 {
		_, _ = fmt.Fprintf(out, "no broken links in the traffic of the last %s\n", res.Window)
		return
	}
	_, _ = fmt.Fprintf(out, "Most requested broken addresses, last %s\n", res.Window)
	if res.Partial {
		_, _ = fmt.Fprintln(out, "the server holds only the most recent requests, so older ones are missing")
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PATH\tHITS\tTARGET\tWHY")
	for _, i := range res.Links {
		target := i.Target
		switch {
		case len(i.Candidates) > 0:
			target = strings.Join(i.Candidates, " or ")
		case target == "":
			target = "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", i.Path, i.Hits, brokenLinkText(target), i.Reason)
	}
	_ = tw.Flush()
	switch {
	case res.Status == brokenLinksAdded:
		_, _ = fmt.Fprintf(out, "added %d redirects\n", len(res.Plan))
	case res.Message != "":
		_, _ = fmt.Fprintf(out, "%s\n", res.Message)
	case res.Status == brokenLinksNothing:
		_, _ = fmt.Fprintln(out, "nothing to add")
	}
}
