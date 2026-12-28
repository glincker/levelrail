package dbaccess

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// AppDatabases creates a logical database with its own owning login, for one app.
type AppDatabases interface {
	CreateAppDatabase(ctx context.Context, name string) (password string, err error)
	DropAppDatabase(ctx context.Context, name string) error
}

var (
	_ AppDatabases = Postgres{}
	_ AppDatabases = MySQL{}
)

// CreateAppDatabase makes login and database both called name; an existing one is never touched.
func (p Postgres) CreateAppDatabase(ctx context.Context, name string) (string, error) {
	// ref: fecfa3706357
	if err := ValidateRoleName(name, p.Admin); err != nil {
		return "", err
	}
	if _, err := p.find(ctx, name); err == nil {
		return "", ErrRoleExists
	} else if !errors.Is(err, ErrRoleNotFound) {
		return "", err
	}
	password, err := GeneratePassword()
	if err != nil {
		return "", err
	}
	verifier, err := ScramVerifier(password)
	if err != nil {
		return "", err
	}
	role := QuoteIdent(name)
	if _, err := p.run(ctx, "CREATE ROLE "+role+" LOGIN PASSWORD "+QuoteLiteral(verifier)+";\n"); err != nil {
		return "", fmt.Errorf("create login %q: %w", name, err)
	}
	if _, err := p.run(ctx, "CREATE DATABASE "+role+" OWNER "+role+";\n"); err != nil {
		_, _ = p.run(context.WithoutCancel(ctx), "DROP ROLE IF EXISTS "+role+";\n")
		return "", fmt.Errorf("create database %q: %w", name, err)
	}
	if _, err := p.run(ctx, "REVOKE CONNECT ON DATABASE "+role+" FROM PUBLIC;\n"); err != nil {
		_ = p.DropAppDatabase(context.WithoutCancel(ctx), name)
		return "", fmt.Errorf("lock down database %q: %w", name, err)
	}
	return password, nil
}

// DropAppDatabase removes what CreateAppDatabase made, data included.
func (p Postgres) DropAppDatabase(ctx context.Context, name string) error {
	if err := ValidateRoleName(name, p.Admin); err != nil {
		return err
	}
	role := QuoteIdent(name)
	_, err := p.run(ctx, "DROP DATABASE IF EXISTS "+role+";\nDROP ROLE IF EXISTS "+role+";\n")
	return err
}

// CreateAppDatabase makes account and schema both called name; an existing one is never touched.
func (m MySQL) CreateAppDatabase(ctx context.Context, name string) (string, error) {
	if err := checkNewRole(CreateParamsIn{Role: name, Preset: PresetOwner}, m.Database, mysqlMaxUserLen); err != nil {
		return "", err
	}
	roles, err := m.ListRoles(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range roles {
		if r.Name == name {
			return "", ErrRoleExists
		}
	}
	password, err := GeneratePassword()
	if err != nil {
		return "", err
	}
	ident := "`" + strings.ReplaceAll(name, "`", "``") + "`"
	// Without IF NOT EXISTS an existing schema fails here, before anything could drop it.
	if _, err := m.run(ctx, "CREATE DATABASE "+ident+";\n"); err != nil {
		return "", fmt.Errorf("create database %q: %w", name, err)
	}
	user := mysqlString(name) + "@'%'"
	sql := "CREATE USER " + user + " IDENTIFIED BY " + mysqlString(password) + ";\nGRANT ALL PRIVILEGES ON " + mysqlDatabaseIdent(name) + ".* TO " + user + ";\n"
	if _, err := m.run(ctx, sql); err != nil {
		_ = m.DropAppDatabase(context.WithoutCancel(ctx), name)
		return "", fmt.Errorf("create account %q: %w", name, err)
	}
	return password, nil
}

// DropAppDatabase removes what CreateAppDatabase made, data included.
func (m MySQL) DropAppDatabase(ctx context.Context, name string) error {
	if err := ValidateRoleName(name, m.Database); err != nil {
		return err
	}
	ident := "`" + strings.ReplaceAll(name, "`", "``") + "`"
	_, err := m.run(ctx, "DROP DATABASE IF EXISTS "+ident+";\nDROP USER IF EXISTS "+mysqlString(name)+"@'%';\n")
	return err
}
