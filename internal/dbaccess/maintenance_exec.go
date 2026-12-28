package dbaccess

import "context"

// RunScript runs a script the caller built from fixed statements and quoted identifiers,
// outside a transaction, as the database console does.
func (p Postgres) RunScript(ctx context.Context, script string) (string, error) {
	// ref: f0b9a07d85ea
	return p.run(ctx, script)
}
