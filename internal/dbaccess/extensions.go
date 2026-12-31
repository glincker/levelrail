package dbaccess

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Sentinel errors the API maps to status codes.
var (
	ErrExtensionName      = errors.New("invalid extension name")
	ErrExtensionUnknown   = errors.New("extension is not available on this server")
	ErrExtensionNotLoaded = errors.New("extension is not installed")
	ErrExtensionProtected = errors.New("extension is required by the engine and cannot be removed")
)

// Extension is one row of pg_available_extensions joined with installed state.
type Extension struct {
	Name             string `json:"name"`
	DefaultVersion   string `json:"default_version"`
	InstalledVersion string `json:"installed_version,omitempty"`
	Installed        bool   `json:"installed"`
	Comment          string `json:"comment,omitempty"`
}

const listExtensionsSQL = `SELECT a.name, coalesce(a.default_version, ''), coalesce(e.extversion, ''), (e.extname IS NOT NULL)::text, coalesce(a.comment, '')
FROM pg_available_extensions a LEFT JOIN pg_extension e ON e.extname = a.name ORDER BY a.name;`

var extensionNameRE = lazyre.New(`^[A-Za-z0-9_.-]{1,63}$`)

// ListExtensions returns every extension the server ships, with installed state.
func (p Postgres) ListExtensions(ctx context.Context) ([]Extension, error) {
	// ref: 5f74515ff317
	out, err := p.run(ctx, listExtensionsSQL+"\n")
	if err != nil {
		return nil, fmt.Errorf("list extensions: %w", err)
	}
	return parseExtensions(out)
}

func parseExtensions(out string) ([]Extension, error) {
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord = 5
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("list extensions: parse: %w", err)
	}
	exts := make([]Extension, 0, len(rows))
	for _, row := range rows {
		exts = append(exts, Extension{Name: row[0], DefaultVersion: row[1], InstalledVersion: row[2], Installed: row[3] == "true", Comment: row[4]})
	}
	return exts, nil
}

// extensionByName finds name in the listing; the name never reaches SQL unless it matched a server-reported one.
func extensionByName(exts []Extension, name string) (Extension, error) {
	if !extensionNameRE.MatchString(name) {
		return Extension{}, ErrExtensionName
	}
	for _, e := range exts {
		if e.Name == name {
			return e, nil
		}
	}
	return Extension{}, ErrExtensionUnknown
}

func enableExtensionSQL(name string) string {
	return "CREATE EXTENSION IF NOT EXISTS " + QuoteIdent(name) + ";\n"
}

func disableExtensionSQL(name string, cascade bool) string {
	sql := "DROP EXTENSION " + QuoteIdent(name)
	if cascade {
		sql += " CASCADE"
	}
	return sql + ";\n"
}

// EnableExtension installs name when the server ships it.
func (p Postgres) EnableExtension(ctx context.Context, name string) (Extension, error) {
	exts, err := p.ListExtensions(ctx)
	if err != nil {
		return Extension{}, err
	}
	ext, err := extensionByName(exts, name)
	if err != nil {
		return Extension{}, err
	}
	if _, err := p.run(ctx, enableExtensionSQL(ext.Name)); err != nil {
		return Extension{}, fmt.Errorf("enable extension: %w", err)
	}
	ext.Installed, ext.InstalledVersion = true, ext.DefaultVersion
	return ext, nil
}

// DisableExtension drops an installed extension. Without cascade, dependent objects make the engine refuse.
func (p Postgres) DisableExtension(ctx context.Context, name string, cascade bool) error {
	if name == "plpgsql" {
		return ErrExtensionProtected
	}
	exts, err := p.ListExtensions(ctx)
	if err != nil {
		return err
	}
	ext, err := extensionByName(exts, name)
	if err != nil {
		return err
	}
	if !ext.Installed {
		return ErrExtensionNotLoaded
	}
	if _, err := p.run(ctx, disableExtensionSQL(ext.Name, cascade)); err != nil {
		return fmt.Errorf("disable extension: %w", err)
	}
	return nil
}
