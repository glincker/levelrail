package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

// stackFileDocs parses the request files; parse problems surface later from build.
func stackFileDocs(req stackRequest) []*iac.Document {
	sources := make([]iac.Source, len(req.Files))
	for i, f := range req.Files {
		sources[i] = iac.Source{Name: f.Name, Data: []byte(f.Content)}
	}
	docs, issues := iac.ParseDocuments(sources)
	if len(issues) > 0 {
		return nil
	}
	return docs
}

// newStackProject names the project a new stack lands in: the request's own,
// else the single Project document in the files. declared says the files hold it.
func newStackProject(req stackRequest) (name string, declared bool, err error) {
	var projects []string
	for _, d := range stackFileDocs(req) {
		if d.Kind == iac.KindProject {
			projects = append(projects, d.Name)
		}
	}
	sort.Strings(projects)
	if req.Project != "" {
		for _, p := range projects {
			if p == req.Project {
				return req.Project, true, nil
			}
		}
		return req.Project, false, nil
	}
	switch len(projects) {
	case 1:
		return projects[0], true, nil
	case 0:
		return "", false, fmt.Errorf("the files name no project: add a Project document, or pass the project the stack belongs to")
	}
	return "", false, fmt.Errorf("the files hold several Project documents (%s): pass the project this stack belongs to", strings.Join(projects, ", "))
}

func missingProjectMessage(project string) string {
	return fmt.Sprintf("project %q does not exist and this caller cannot create it: create it first with 'projects create --name NAME' in the CLI or in the dashboard, then apply again", project)
}

// liveProjects returns the project of the live resource a document names, keyed by the name
// that matched. A compose app matches through its member services.
func (rt *Router) liveProjects(ctx context.Context, kind iac.Kind, name string) (map[string]string, error) {
	out := map[string]string{}
	if kind == iac.KindDatabase {
		d, err := rt.databases.GetDesiredDatabase(ctx, name)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("load database: %w", err)
		}
		if d.ProjectID != "" {
			out[name] = d.ProjectID
		}
		return out, nil
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	for _, s := range svcs {
		if (s.Name == name || s.AppID == name) && s.ProjectID != "" {
			out[s.Name] = s.ProjectID
		}
	}
	return out, nil
}

// callerSeesProjectOf reports whether the caller may be told which project holds a resource.
func (rt *Router) callerSeesProjectOf(r *http.Request, kind iac.Kind, name, projectID string) bool {
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		return false
	}
	prefix := resourcePrefixApp
	if kind == iac.KindDatabase {
		prefix = resourcePrefixDatabase
	}
	if db := rt.teamDB(); scope.teams != nil && db != nil {
		team, err := db.TeamOfProject(r.Context(), projectID)
		if err != nil || !scope.teams.allowsProject(team, projectID) {
			return false
		}
	}
	return scope.authorize(abilities, policies, AbilityRead, prefix, name)
}

// adoptSkip keeps a resource that already belongs to another project where it is, noting why.
func (rt *Router) adoptSkip(r *http.Request, req *stackRequest, chosen string) func(iac.Kind, string) bool {
	return func(kind iac.Kind, name string) bool {
		live, err := rt.liveProjects(r.Context(), kind, name)
		if err != nil {
			rt.logger.Warn("api: adopt: read live resource failed", slog.String("name", name), slog.String("error", err.Error()))
			req.adoptNotes = append(req.adoptNotes, fmt.Sprintf("%s/%s could not be checked, so adopt left it out", kind, name))
			return true
		}
		for match, projectID := range live {
			if projectID == chosen {
				continue
			}
			where := "another project"
			if rt.callerSeesProjectOf(r, kind, match, projectID) {
				where = fmt.Sprintf("project %q", rt.projectName(r.Context(), projectID))
			}
			req.adoptNotes = append(req.adoptNotes, fmt.Sprintf("%s/%s already belongs to %s, so adopt left it out", kind, name, where))
			return true
		}
		return false
	}
}

// assignAdoptProject puts adopted resources that have no project into the chosen one,
// declaring it when it does not exist yet. A parse problem is left for the build to report.
func (rt *Router) assignAdoptProject(r *http.Request, req *stackRequest) {
	if !req.Adopt || req.Project == "" {
		return
	}
	ctx := r.Context()
	chosen, found := rt.projectByName(ctx, req.Project)
	skip := rt.adoptSkip(r, req, chosen.ID)
	assigned := false
	for i, f := range req.Files {
		out, changed, err := iac.AssignProject([]byte(f.Content), req.Project, skip)
		if err != nil || !changed {
			continue
		}
		req.Files[i].Content, assigned = string(out), true
	}
	if !assigned || found {
		return
	}
	if _, declared, err := newStackProject(*req); err != nil || declared {
		return
	}
	if doc, err := iac.ProjectDocument(req.Project); err == nil {
		req.Files = append(req.Files, iacFile{Name: "adopt-project.yaml", Content: string(doc)})
	}
}

// mayCreateProject mirrors the direct project create: the write ability, never a
// CI or stack-scoped token, whose reach ends at its own stack.
func (rt *Router) mayCreateProject(r *http.Request) bool {
	c := rt.stackCaller(r)
	if c.isCI {
		return false
	}
	_, _, abilities, err := rt.callerPrincipal(r)
	if err != nil || !hasAbility(abilities, AbilityWrite) {
		return false
	}
	if c.kind == store.PrincipalTypeToken {
		if ts := rt.tokenStackScopes(); ts != nil {
			sc, err := ts.GetAPITokenStackScope(r.Context(), c.id)
			if err != nil || sc != nil {
				return false
			}
		}
	}
	return true
}

// createProjectForStack makes the project a first apply declared. It writes the response on failure.
func (rt *Router) createProjectForStack(w http.ResponseWriter, r *http.Request, name string) (store.Project, bool) {
	team, ok := rt.resolveProjectTeam(w, r, "")
	if !ok {
		return store.Project{}, false
	}
	id, err := randomProjectID()
	if err != nil {
		rt.internalError(w, "api: stack create project: generate id failed", err)
		return store.Project{}, false
	}
	p := store.Project{ID: id, Name: name, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	// Nothing may join the project before its team is known.
	release := lockRunKeys()
	defer release()
	if err := rt.projects.SaveProject(r.Context(), p); err != nil {
		rt.internalError(w, "api: stack create project failed", err, slog.String("id", id))
		return store.Project{}, false
	}
	if err := rt.organizations.SetProjectOrganization(r.Context(), id, team); err != nil {
		rt.internalError(w, "api: stack create project: assign team failed", err, slog.String("project_id", id))
		return store.Project{}, false
	}
	release()
	p.OrgID = team
	rt.auditStack(r, auditStackCreate, map[string]any{"project": name, "created_with_stack": true})
	return p, true
}

// emptyStackReason explains why the files plan to zero resources, naming what the project filter dropped.
func emptyStackReason(req stackRequest, project string) string {
	return strings.Join(append([]string{emptyStackReasonMax(req, project, 0)}, req.adoptNotes...), "; ")
}

// emptyStackReasonMax lists at most maxNames dropped documents; 0 lists all.
func emptyStackReasonMax(req stackRequest, project string, maxNames int) string {
	docs := stackFileDocs(req)
	if len(docs) == 0 {
		return "the files hold no resource documents, so there is nothing to create"
	}
	kept := map[*iac.Document]bool{}
	for _, d := range iac.FilterProject(docs, project) {
		kept[d] = true
	}
	var dropped []string
	for _, d := range docs {
		if !kept[d] {
			dropped = append(dropped, string(d.Kind)+"/"+d.Name)
		}
	}
	if len(dropped) == 0 {
		return "the files plan to zero resources, so there is nothing to create"
	}
	total := len(dropped)
	more := ""
	if maxNames > 0 && total > maxNames {
		dropped, more = dropped[:maxNames], fmt.Sprintf(" and %d more", total-maxNames)
	}
	return fmt.Sprintf("the plan is empty: the project filter %q dropped %d of %d documents (%s%s); name the right project or fix their spec.project", project, total, len(docs), strings.Join(dropped, ", "), more)
}

// resolveNewStack decides project and emptiness for a stack that does not exist yet.
// It answers the HTTP error itself and reports whether the project must be created.
func (rt *Router) resolveNewStack(w http.ResponseWriter, r *http.Request, req stackRequest) (project string, create, ok bool) {
	project, declared, err := newStackProject(req)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return "", false, false
	}
	if _, found := rt.projectByName(r.Context(), project); !found {
		if !declared || !rt.mayCreateProject(r) {
			writeError(w, http.StatusUnprocessableEntity, missingProjectMessage(project))
			return "", false, false
		}
		create = true
	}
	return project, create, true
}
