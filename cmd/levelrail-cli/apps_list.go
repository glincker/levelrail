package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
)

// --max-items/--starting-token use server-side limit/offset so large fleets are not fetched whole.
func runAppsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps list", "print apps as a JSON array to stdout and nothing else", stderr)
	maxItemsFlag := fs.Int("max-items", 0, "cap the number of apps returned by this call (server-side limit, AWS CLI's own --max-items); 0 means every app, same as omitting it")
	environmentFlag := fs.String("environment", "", "only apps in this environment (name or id)")
	var tags repeatedFlag
	fs.Var(&tags, "tag", "only apps carrying this tag; repeat to require every one")
	anyTagFlag := fs.Bool("any-tag", false, "with repeated --tag, keep apps carrying any one of them")
	startingTokenFlag := fs.String("starting-token", "", "resume from the next_token a previous --max-items call printed, to fetch the next page")
	lo := registerListOpts(fs)
	q := fs.String("q", "", "only apps whose name or image contains this text; with --max-items or --starting-token only the fetched page is searched")
	matching := func(apps []appResource) []appResource {
		return filterItems(apps, *q != "", func(a appResource) bool { return matchesText(*q, a.Name, a.Image) })
	}
	showEnvFlag := fs.Bool("show-env", false, "include plain env values in json, yaml and ndjson output (omitted by default so a list does not leak them)")
	previewsFlag := fs.Bool("previews", false, "show pull request previews in the table; json, yaml and ndjson always include them")
	allProfilesP := registerAllProfiles(fs)
	wo := registerWatch(fs, lookupEnv)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps list [flags]\n\nLists every app the caller's token can read. --json always prints a bare\narray. With --max-items or --starting-token, next_token and total_count go\nto stderr as \"next_token=N total_count=M\", so a script can page through a\nlarge fleet without the stdout shape changing. JSON rows carry app_kind and\npreview.state (none, queued, rendering, ready or failed), and summary with restarts and, for\ndatabases, db_size_bytes when the node answered in time; the table omits them.\nThe table also hides pull request previews unless --previews is set.\n--q filters on this side; while paging it searches only the fetched page.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	if *allProfilesP {
		return wo.run(stdout, jsonOut, func() int {
			if *maxItemsFlag != 0 || *startingTokenFlag != "" {
				return reportError(stdout, stderr, jsonOut, newValidationError("apps list: --all-profiles cannot be combined with --max-items or --starting-token"))
			}
			results, err := runAcrossProfiles(prog, lookupEnv, func(c *Client) (any, error) {
				apps, err := c.ListAppsFiltered(context.Background(), apiclient.AppListQuery{Environment: *environmentFlag, Tags: tags, AnyTag: *anyTagFlag})
				if err != nil {
					return nil, err
				}
				apps = applyListOpts(matching(apps), lo)
				fillPreviewState(apps)
				return structuredApps(apps, *showEnvFlag), nil
			})
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			return renderAcrossProfiles(stdout, stderr, of, results, func(data any) {
				if apps, ok := data.([]appResource); ok {
					printFoldedAppsTable(stdout, apps, *previewsFlag)
				}
			})
		})
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	return wo.run(stdout, jsonOut, func() int {

		if *maxItemsFlag == 0 && *startingTokenFlag == "" {
			apps, err := client.ListAppsFiltered(context.Background(), apiclient.AppListQuery{Environment: *environmentFlag, Tags: tags, AnyTag: *anyTagFlag})
			if err != nil {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("list apps: %w", err))
			}
			apps = applyListOpts(matching(apps), lo)
			fillPreviewState(apps)
			return writeResult(stdout, stderr, of, structuredApps(apps, *showEnvFlag), func() { printFoldedAppsTable(stdout, apps, *previewsFlag) })
		}

		offset := 0
		if *startingTokenFlag != "" {
			if *maxItemsFlag == 0 {
				// The server applies offset only alongside a limit, so offset alone would silently return everything.
				return reportError(stdout, stderr, jsonOut, newValidationError("apps list: --starting-token requires --max-items (the server only pages a result when a limit is set)"))
			}
			n, perr := strconv.Atoi(*startingTokenFlag)
			if perr != nil || n < 0 {
				return reportError(stdout, stderr, jsonOut, newValidationError("apps list: --starting-token must be a non-negative integer offset from a previous call's next_token, got %q", *startingTokenFlag))
			}
			offset = n
		}

		page, err := client.ListAppsPage(context.Background(), apiclient.ListAppsOptions{Limit: *maxItemsFlag, Offset: offset, Environment: *environmentFlag, Tags: tags, AnyTag: *anyTagFlag})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list apps: %w", err))
		}
		page.Items = applyListOpts(matching(page.Items), lo)
		fillPreviewState(page.Items)
		nextToken := ""
		if page.NextOffset > 0 {
			nextToken = strconv.Itoa(page.NextOffset)
		}
		_, _ = fmt.Fprintf(stderr, "next_token=%s total_count=%d\n", nextToken, page.TotalCount)

		return writeResult(stdout, stderr, of, structuredApps(page.Items, *showEnvFlag), func() {
			printFoldedAppsTable(stdout, page.Items, *previewsFlag)
			if nextToken != "" {
				_, _ = fmt.Fprintf(stdout, "more: rerun with --starting-token %s\n", nextToken)
			}
		})
	})
}

// printFoldedAppsTable leaves previews out of the table and says how many, so the fold is never silent.
func printFoldedAppsTable(out io.Writer, apps []appResource, showPreviews bool) {
	if showPreviews {
		printAppsTable(out, apps)
		return
	}
	shown := make([]appResource, 0, len(apps))
	for _, a := range apps {
		if a.PreviewOf == nil {
			shown = append(shown, a)
		}
	}
	hidden := len(apps) - len(shown)
	// With only previews, an empty table would claim there are no apps.
	if len(shown) > 0 || hidden == 0 {
		printAppsTable(out, shown)
	}
	if hidden > 0 {
		_, _ = fmt.Fprintf(out, "previews hidden: %d (--previews shows them)\n", hidden)
	}
}

// fillPreviewState makes the JSON carry an explicit "none" when the server omitted the card, so scripts never branch on a missing key.
func fillPreviewState(apps []appResource) {
	for i := range apps {
		if apps[i].Preview == nil {
			apps[i].Preview = &apiclient.AppPreviewCard{State: "none"}
		} else if apps[i].Preview.State == "" {
			apps[i].Preview.State = "none"
		}
	}
}

// structuredApps drops plain env values from a copy so structured output never leaks them unless asked.
func structuredApps(apps []appResource, showEnv bool) []appResource {
	if showEnv {
		return apps
	}
	out := make([]appResource, len(apps))
	for i, a := range apps {
		a.Env = nil
		out[i] = a
	}
	return out
}
