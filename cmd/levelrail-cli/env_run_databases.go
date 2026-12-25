package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/localenv"
)

const (
	boundSourceDatabase = "database"
	envKindProduction   = "production"
)

// envRunDatabase is one database the command reaches through a local port.
type envRunDatabase struct {
	name   string // the database the app uses
	target string // the database the port leads to: the same one, or a branch of it
	info   apiclient.DatabaseResource
	port   int
	bound  []apiclient.BoundEnvEntry
}

func (d envRunDatabase) host() string { return "db-" + d.name }

func (d envRunDatabase) isBranch() bool { return d.target != d.name }

type envRunDBOptions struct {
	app            string
	branches       []string
	includeSecrets bool
	yes            bool
}

// planRunDatabases resolves the databases env points at and asks about the ones not in confirmed.
// partial means secrets are still to come: notes and an unknown branch wait for the final pass.
func planRunDatabases(ctx context.Context, client *Client, env map[string]string, confirmed []envRunDatabase, partial bool, o envRunDBOptions, stderr io.Writer) ([]envRunDatabase, error) {
	notes := stderr
	if partial {
		notes = io.Discard
	}
	dbs, err := findRunDatabases(ctx, client, env, o, notes)
	var unknown unknownBranchError
	if err != nil && (!partial || !errors.As(err, &unknown)) {
		return nil, err
	}
	known := map[string]bool{}
	for _, d := range confirmed {
		known[d.target] = true
	}
	var ask []envRunDatabase
	for _, d := range dbs {
		if !known[d.target] {
			ask = append(ask, d)
		}
	}
	if len(ask) == 0 {
		return dbs, nil
	}
	return dbs, confirmRunDatabases(ctx, client, ask, o, stderr)
}

// attachRunDatabases opens one loopback port per database, points env at them and returns the function that closes them.
func attachRunDatabases(ctx context.Context, client *Client, env map[string]string, dbs []envRunDatabase, o envRunDBOptions, stderr io.Writer) (func(), error) {
	if len(dbs) == 0 {
		_, _ = fmt.Fprintf(stderr, "env run: app %q uses no managed database, nothing to open\n", o.app)
		return func() {}, nil
	}
	stop, err := openRunTunnels(ctx, client, dbs, stderr)
	if err != nil {
		return nil, err
	}
	if err := pointEnvAtTunnels(ctx, client, env, dbs, o, stderr); err != nil {
		stop()
		return nil, err
	}
	return stop, nil
}

// findRunDatabases lists the linked databases plus managed ones a hand written variable names, with branches applied.
func findRunDatabases(ctx context.Context, client *Client, env map[string]string, o envRunDBOptions, stderr io.Writer) ([]envRunDatabase, error) {
	bound, err := client.ListBoundEnv(ctx, o.app)
	if err != nil {
		return nil, fmt.Errorf("list linked databases of app %q: %w", o.app, err)
	}
	all, err := client.ListDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	links := map[string][]apiclient.BoundEnvEntry{}
	for _, b := range bound {
		if b.Source == boundSourceDatabase {
			links[b.SourceName] = append(links[b.SourceName], b)
		}
	}
	infos := make(map[string]apiclient.DatabaseResource, len(all))
	hosts := make([]string, 0, len(all))
	for _, d := range all {
		infos[d.Name] = d
		hosts = append(hosts, "db-"+d.Name)
	}
	for _, h := range localenv.Hosts(env, hosts) {
		if name := strings.TrimPrefix(h, "db-"); links[name] == nil {
			links[name] = []apiclient.BoundEnvEntry{}
		}
	}
	var out []envRunDatabase
	for name, entries := range links {
		info, ok := infos[name]
		if !ok {
			_, _ = fmt.Fprintf(stderr, "env run: %q is not a managed database, its variables keep their server values\n", safeTerminalText(name))
			continue
		}
		out = append(out, envRunDatabase{name: name, target: name, info: info, bound: entries})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	var missing error
	for _, b := range o.branches {
		err := useRunBranch(ctx, client, out, infos, b)
		var unknown unknownBranchError
		if errors.As(err, &unknown) {
			missing = err
		} else if err != nil {
			return nil, err
		}
	}
	return out, missing
}

// unknownBranchError marks a branch no database found so far owns.
type unknownBranchError struct{ error }

func (e unknownBranchError) Unwrap() error { return e.error }

// useRunBranch swaps the one database that owns branch for the branch itself.
func useRunBranch(ctx context.Context, client *Client, dbs []envRunDatabase, infos map[string]apiclient.DatabaseResource, branch string) error {
	var failures []error
	for i := range dbs {
		node, err := client.GetDatabaseBranch(ctx, dbs[i].name, branch)
		if err != nil {
			if !isBranchNotFound(err) {
				failures = append(failures, fmt.Errorf("look up branch %q of %q: %w", branch, dbs[i].name, err))
			}
			continue
		}
		if node.Parent != dbs[i].name && node.Root != dbs[i].name {
			continue
		}
		if node.State != "ready" {
			return newValidationError("branch %q is %s, wait until it is ready", branch, safeTerminalText(node.State))
		}
		info, ok := infos[node.Name]
		if !ok {
			return newValidationError("branch %q is not visible to you", branch)
		}
		if dbs[i].isBranch() {
			return newValidationError("database %q already uses branch %q, give only one --branch for it", dbs[i].name, dbs[i].target)
		}
		dbs[i].target, dbs[i].info = node.Name, info
		return nil
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	return unknownBranchError{newValidationError("no database of this app has a branch named %q", branch)}
}

// confirmRunDatabases names the environment and asks first when the app or a database is protected or production.
func confirmRunDatabases(ctx context.Context, client *Client, dbs []envRunDatabase, o envRunDBOptions, stderr io.Writer) error {
	app, err := client.GetApp(ctx, o.app)
	if err != nil {
		return fmt.Errorf("get app %q: %w", o.app, err)
	}
	envs, err := client.ListAllEnvironments(ctx)
	if err != nil {
		return fmt.Errorf("check which environment the databases belong to: %w", err)
	}
	targets := map[string]bool{}
	for _, d := range dbs {
		targets[d.target] = true
	}
	var risky []string
	appEnv, onlyBranches := "none", true
	for _, d := range dbs {
		onlyBranches = onlyBranches && d.isBranch()
	}
	visible, flagged := map[string]bool{}, map[string]bool{}
	for _, e := range envs {
		visible[e.ID] = true
		guarded := e.Protected || e.Kind == envKindProduction
		if e.ID == app.EnvironmentID {
			appEnv = e.Name
			// A run on branches only never touches the environment's own data.
			if guarded && !onlyBranches {
				risky = append(risky, fmt.Sprintf("app %s in %s", o.app, e.Name))
			}
		}
		if !guarded {
			continue
		}
		members, lerr := client.ListDatabasesInEnvironment(ctx, e.ID)
		if lerr != nil {
			return fmt.Errorf("list databases in environment %q: %w", e.Name, lerr)
		}
		for _, m := range members {
			if targets[m.Name] {
				flagged[m.Name] = true
				risky = append(risky, fmt.Sprintf("database %s in %s", m.Name, e.Name))
			}
		}
	}
	// An environment the caller cannot list may be production, so it is asked about too.
	if app.EnvironmentID != "" && !visible[app.EnvironmentID] {
		appEnv = "not visible to you"
		if !onlyBranches {
			risky = append(risky, fmt.Sprintf("app %s in an environment you cannot see", o.app))
		}
	}
	for _, d := range dbs {
		if flagged[d.target] {
			continue
		}
		network, nerr := client.GetDatabaseNetwork(ctx, d.target)
		if nerr != nil {
			risky = append(risky, fmt.Sprintf("database %s, whose environment could not be read", d.target))
		} else if id := network.Scope.EnvironmentID; id != "" && !visible[id] {
			risky = append(risky, fmt.Sprintf("database %s in an environment you cannot see", d.target))
		}
	}
	_, _ = fmt.Fprintf(stderr, "env run: app %s, environment %s\n", safeTerminalText(o.app), safeTerminalText(appEnv))
	if len(risky) == 0 {
		return nil
	}
	return confirmAction(envRunStdin, stderr, fmt.Sprintf("Your local command will read and write live data (%s). Continue", safeTerminalText(strings.Join(risky, ", "))), o.yes, "--yes")
}

// openRunTunnels binds loopback ports only and proves each database answers before the command starts.
func openRunTunnels(ctx context.Context, client *Client, dbs []envRunDatabase, stderr io.Writer) (func(), error) {
	tctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	stop := func() {
		cancel()
		wg.Wait()
	}
	var refused []string
	var refusal *apiError
	for i := range dbs {
		target := dbs[i].target
		dial := func(dctx context.Context) (net.Conn, error) { return client.DialDatabaseTunnel(dctx, target) }
		probe, err := dial(tctx)
		var apiErr *apiError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
			refused, refusal = append(refused, target), apiErr
			continue
		}
		if err != nil {
			stop()
			return nil, err
		}
		_ = probe.Close()
		if refusal != nil {
			continue
		}
		ln, err := (&net.ListenConfig{}).Listen(tctx, "tcp", net.JoinHostPort(localenv.LoopbackHost, "0"))
		if err != nil {
			stop()
			return nil, fmt.Errorf("open a local port for database %q: %w", target, err)
		}
		dbs[i].port = ln.Addr().(*net.TCPAddr).Port
		wg.Add(1)
		go func() {
			defer wg.Done()
			serveTunnel(tctx, ln, dial, stderr)
		}()
		_, _ = fmt.Fprintf(stderr, "env run: database %s on %s\n", safeTerminalText(target), ln.Addr())
		if dbs[i].info.TLSEnabled {
			_, _ = fmt.Fprintf(stderr, "env run: %s uses TLS with its own certificate; a client that checks the host name must trust that certificate or it will refuse %s\n", safeTerminalText(target), localenv.LoopbackHost)
		}
	}
	if refusal != nil {
		stop()
		return nil, fmt.Errorf("your login may not open a local port to: %s. To run without databases, leave out --with-databases and --branch; the variables then keep their server addresses. %w",
			safeTerminalText(strings.Join(refused, ", ")), refusal)
	}
	return stop, nil
}

// pointEnvAtTunnels rewrites addresses, then fills in linked variables the server could not resolve for a local reader.
func pointEnvAtTunnels(ctx context.Context, client *Client, env map[string]string, dbs []envRunDatabase, o envRunDBOptions, stderr io.Writer) error {
	targets := make([]localenv.Target, 0, len(dbs))
	linked := map[string]bool{}
	for _, d := range dbs {
		targets = append(targets, localenv.Target{Host: d.host(), Port: d.port})
		for _, b := range d.bound {
			linked[b.Key] = true
			// A database link wins over a plain variable of the same name, as it does on the server.
			if !b.Masked {
				env[b.Key] = b.Value
			}
		}
	}
	res := localenv.Rewrite(env, targets)
	var withheld, oldLogin []string
	for _, d := range dbs {
		missing, err := fillLinkedVariables(ctx, client, env, d, o.includeSecrets, stderr)
		if err != nil {
			return err
		}
		withheld = append(withheld, missing...)
		for _, b := range d.bound {
			delete(res.NoPort, b.Key)
		}
	}
	for _, k := range res.Changed {
		if !linked[k] {
			oldLogin = append(oldLogin, k)
		}
	}
	noteNames(stderr, "local addresses set in", append(oldLogin, linkedPresent(env, linked)...))
	if len(o.branches) > 0 {
		noteNames(stderr, "these are not database links and keep the login of the original database, which a branch refuses:", oldLogin)
	}
	hosts := make([]string, 0, len(res.NoPort))
	for k, p := range res.NoPort {
		hosts = append(hosts, k+" (use port "+strconv.Itoa(p)+")")
	}
	noteNames(stderr, "no port variable found next to", hosts)
	if o.includeSecrets {
		noteNames(stderr, "not available on this machine:", withheld)
	} else {
		noteNames(stderr, "withheld, add --include-secrets to pass:", withheld)
	}
	return nil
}

func linkedPresent(env map[string]string, linked map[string]bool) []string {
	var out []string
	for k := range linked {
		if _, ok := env[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

func noteNames(w io.Writer, what string, names []string) {
	if len(names) == 0 {
		return
	}
	sort.Strings(names)
	_, _ = fmt.Fprintf(w, "env run: %s %s\n", what, safeTerminalText(strings.Join(names, ", ")))
}

// fillLinkedVariables sets d's linked variables for the local port and returns the names it had to leave out.
func fillLinkedVariables(ctx context.Context, client *Client, env map[string]string, d envRunDatabase, includeSecrets bool, stderr io.Writer) ([]string, error) {
	login := localenv.Login{Engine: d.info.Engine, User: d.target, Database: d.target, Port: d.port, TLS: d.info.TLSEnabled}
	havePassword := !localenv.NeedsPassword(d.info.Engine)
	if includeSecrets && needsRunPassword(env, d) {
		_, _ = fmt.Fprintf(stderr, "env run: confirm to read the password of database %s\n", safeTerminalText(d.target))
		cred, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.DatabaseRevealedCredential, error) {
			return client.RevealDatabaseCredentials(ctx, d.target, p)
		})
		if err != nil {
			return nil, fmt.Errorf("read the password of database %q: %w", d.target, err)
		}
		login.Password, havePassword = cred.Password, true
	}
	var missing []string
	for _, b := range d.bound {
		_, present := env[b.Key]
		switch b.Field {
		case "host", "read_host":
			env[b.Key] = localenv.LoopbackHost
		case "port", "read_port", "tls_port":
			env[b.Key] = strconv.Itoa(d.port)
		case "username", "database":
			env[b.Key] = d.target
		case "password":
			switch {
			case includeSecrets && login.Password != "":
				env[b.Key] = login.Password
			case !includeSecrets || d.isBranch() || !present:
				delete(env, b.Key)
				missing = append(missing, b.Key)
			}
		case "url", "read_url", "direct_url":
			secretURL := localenv.NeedsPassword(d.info.Engine) || redisFamily(d.info.Engine)
			if present && !d.isBranch() && (includeSecrets || !secretURL) {
				continue
			}
			u, known := localenv.URL(login)
			if !known || !havePassword || redisFamily(d.info.Engine) || (secretURL && !includeSecrets) {
				delete(env, b.Key)
				missing = append(missing, b.Key)
				continue
			}
			env[b.Key] = u
		default:
			if d.isBranch() || !present {
				delete(env, b.Key)
				missing = append(missing, b.Key)
			}
		}
	}
	return missing, nil
}

// needsRunPassword is true when a linked variable needs a password the app export did not carry.
func needsRunPassword(env map[string]string, d envRunDatabase) bool {
	if !localenv.NeedsPassword(d.info.Engine) {
		return false
	}
	for _, b := range d.bound {
		switch b.Field {
		case "password", "url", "read_url", "direct_url":
			if _, ok := env[b.Key]; !ok || d.isBranch() {
				return true
			}
		}
	}
	return false
}

// redisFamily databases keep a withheld URL withheld: their password cannot be read back, and a URL without it would mislead.
func redisFamily(engine string) bool {
	switch engine {
	case "redis", "valkey", "keydb", "dragonfly":
		return true
	}
	return false
}
