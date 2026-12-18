package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

type projectGroupMember struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type projectGroup struct {
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	Position int                  `json:"position"`
	Members  []projectGroupMember `json:"members"`
}

func projectGroupsPath(c *Client, project string) string {
	// ref: 7766437825e4
	return fmt.Sprintf("/api/v1/projects/%s/groups", url.PathEscape(resolveProjectID(c, project)))
}

func projectGroupPath(c *Client, project, groupID string) string {
	return fmt.Sprintf("/api/v1/projects/%s/groups/%s", url.PathEscape(resolveProjectID(c, project)), url.PathEscape(groupID))
}

func projectGroupMembersPath(c *Client, project, groupID string) string {
	return fmt.Sprintf("/api/v1/projects/%s/groups/%s/members", url.PathEscape(resolveProjectID(c, project)), url.PathEscape(groupID))
}

func listProjectGroups(ctx context.Context, c *Client, project string) ([]projectGroup, error) {
	raw, err := c.Raw(ctx, mGet, projectGroupsPath(c, project), nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Groups []projectGroup `json:"groups"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Groups, nil
}

// findProjectGroup accepts an id or a name, so users never copy ids by hand.
func findProjectGroup(groups []projectGroup, ref string) (projectGroup, error) {
	var hit []projectGroup
	for _, g := range groups {
		if g.ID == ref {
			return g, nil
		}
		if g.Name == ref {
			hit = append(hit, g)
		}
	}
	if len(hit) == 1 {
		return hit[0], nil
	}
	if len(hit) > 1 {
		return projectGroup{}, fmt.Errorf("group name %q is ambiguous, use the id", ref)
	}
	return projectGroup{}, fmt.Errorf("group %q not found", ref)
}

func callProjectGroup(ctx context.Context, c *Client, method, target string, body any) (any, error) {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = b
	}
	raw, err := c.Raw(ctx, method, target, payload)
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{"ok": true}, nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return string(raw), nil //nolint:nilerr // a non-JSON body is printed as text
	}
	return out, nil
}

func changeGroupMembers(ctx context.Context, c *Client, pos []string, add bool) (any, error) {
	kind, name := pos[2], pos[3]
	if kind != "app" && kind != "database" {
		return nil, fmt.Errorf("kind must be app or database, got %q", kind)
	}
	groups, err := listProjectGroups(ctx, c, pos[0])
	if err != nil {
		return nil, err
	}
	g, err := findProjectGroup(groups, pos[1])
	if err != nil {
		return nil, err
	}
	members := make([]projectGroupMember, 0, len(g.Members)+1)
	for _, m := range g.Members {
		if m.Kind != kind || m.Name != name {
			members = append(members, m)
		}
	}
	if add {
		members = append(members, projectGroupMember{Kind: kind, Name: name})
	}
	return callProjectGroup(ctx, c, "PUT", projectGroupMembersPath(c, pos[0], g.ID), map[string]any{"members": members})
}

func projectGroupVerbs() map[string]parityVerb {
	const jsonHelp = "print the API result as JSON to stdout and nothing else"
	byRef := func(ctx context.Context, c *Client, project, ref string) (projectGroup, error) {
		groups, err := listProjectGroups(ctx, c, project)
		if err != nil {
			return projectGroup{}, err
		}
		return findProjectGroup(groups, ref)
	}
	verbs := map[string]parityVerb{
		"list": {
			label: "apps projects groups list", args: "<project>", nArgs: 1, jsonHelp: jsonHelp,
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				return listProjectGroups(ctx, c, pos[0])
			},
			human: func(out io.Writer, v any, _ []string) {
				groups, _ := v.([]projectGroup)
				if len(groups) == 0 {
					_, _ = fmt.Fprintln(out, "no groups")
					return
				}
				for _, g := range groups {
					names := make([]string, 0, len(g.Members))
					for _, m := range g.Members {
						names = append(names, m.Kind+":"+m.Name)
					}
					_, _ = fmt.Fprintf(out, "%d\t%s\t%s\t%s\n", g.Position, g.ID, g.Name, strings.Join(names, ","))
				}
			},
		},
		"create": {
			label: "apps projects groups create", args: "<project> <name>", nArgs: 2, jsonHelp: jsonHelp,
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				return callProjectGroup(ctx, c, "POST", projectGroupsPath(c, pos[0]), map[string]string{"name": pos[1]})
			},
			human: doneHuman("created group"),
		},
		"rename": {
			label: "apps projects groups rename", args: "<project> <group> <new-name>", nArgs: 3, jsonHelp: jsonHelp,
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				g, err := byRef(ctx, c, pos[0], pos[1])
				if err != nil {
					return nil, err
				}
				return callProjectGroup(ctx, c, "PATCH", projectGroupPath(c, pos[0], g.ID), map[string]string{"name": pos[2]})
			},
			human: doneHuman("renamed group"),
		},
		"move": {
			label: "apps projects groups move", args: "<project> <group> <position>", nArgs: 3, jsonHelp: jsonHelp,
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				n, err := strconv.Atoi(pos[2])
				if err != nil || n < 0 {
					return nil, fmt.Errorf("position must be a non-negative number, got %q", pos[2])
				}
				g, err := byRef(ctx, c, pos[0], pos[1])
				if err != nil {
					return nil, err
				}
				return callProjectGroup(ctx, c, "PATCH", projectGroupPath(c, pos[0], g.ID), map[string]int{"position": n})
			},
			human: doneHuman("moved group"),
		},
		"delete": {
			label: "apps projects groups delete", args: "<project> <group>", nArgs: 2, jsonHelp: jsonHelp,
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				g, err := byRef(ctx, c, pos[0], pos[1])
				if err != nil {
					return nil, err
				}
				return callProjectGroup(ctx, c, "DELETE", projectGroupPath(c, pos[0], g.ID), nil)
			},
			human: doneHuman("deleted group"),
		},
	}
	for _, name := range []string{"assign", "unassign"} {
		add, msg := name == "assign", "removed from group"
		if add {
			msg = "assigned to group"
		}
		verbs[name] = parityVerb{
			label: "apps projects groups " + name, args: "<project> <group> <app|database> <name>", nArgs: 4, jsonHelp: jsonHelp,
			call: func(ctx context.Context, c *Client, pos []string) (any, error) {
				return changeGroupMembers(ctx, c, pos, add)
			},
			human: doneHuman(msg),
		}
	}
	return verbs
}

func runAppsProjectsGroups(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verbs := projectGroupVerbs()
	if len(args) > 0 {
		// An explicit switch keeps the verb list visible to the command tree drift check.
		switch args[0] {
		case "list", "create", "rename", "move", "delete", "assign", "unassign":
			return runParityGroup(prog, "apps projects groups", verbs, args, stdout, stderr, lookupEnv)
		}
	}
	return runParityGroup(prog, "apps projects groups", verbs, args, stdout, stderr, lookupEnv)
}
