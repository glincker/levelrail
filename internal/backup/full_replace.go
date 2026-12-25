package backup

import "context"

// WithFullReplace makes a Postgres restore replace every user schema and large object, not only the public schema.
// source names the database the dump was taken from.
func WithFullReplace(ctx context.Context, source string) context.Context {
	// ref: 088744b555a2
	return withRestoreSource(ctx, source)
}
