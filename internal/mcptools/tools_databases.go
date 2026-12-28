package mcptools

import (
	"context"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerDatabaseTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_databases",
		Description: "List every managed database on the control plane: name, engine, version.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.DatabaseResource, error) {
		databases, err := client.ListDatabases(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list databases: %w", err)
		}
		return nil, databases, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_database",
		Description: "Get one managed database's current desired state: engine, version.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseNameInput) (*mcp.CallToolResult, apiclient.DatabaseResource, error) {
		database, err := client.GetDatabase(ctx, in.Name)
		if err != nil {
			return nil, apiclient.DatabaseResource{}, fmt.Errorf("get database %q: %w", in.Name, err)
		}
		return nil, database, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_database_engines",
		Description: "Database engines this control plane can create: id, label, default version.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.DatabaseEngineResource, error) {
		engines, err := client.ListDatabaseEngines(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list database engines: %w", err)
		}
		return nil, engines, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "create_database",
		Description: "Create a managed database. Async: poll get_database, then link_database_app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createDatabaseInput) (*mcp.CallToolResult, createDatabaseResult, error) {
		out, err := createDatabase(ctx, client, in)
		return nil, out, err
	})

	addTool(server, &mcp.Tool{
		Name:        "list_external_databases",
		Description: "Databases connected or adopted, not run here, with the last health probe. No password.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.ExternalDatabase, error) {
		databases, err := client.ListExternalDatabases(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list external databases: %w", err)
		}
		return nil, databases, nil
	})

	addDatabaseAction(server, "restart_database", "Restart a managed database on the same data. Brief downtime.", "restart", client.RestartDatabase)
	addDatabaseAction(server, "stop_database", "Stop a managed database; data is kept.", "stop", client.StopDatabase)
	addDatabaseAction(server, "start_database", "Start a stopped database.", "start", client.StartDatabase)
}

// addDatabaseAction registers one lifecycle verb; the result carries no credentials.
func addDatabaseAction(server *mcp.Server, name, desc, verb string, run func(context.Context, string) (apiclient.DatabaseResource, error)) {
	addTool(server, &mcp.Tool{Name: name, Description: desc},
		func(ctx context.Context, _ *mcp.CallToolRequest, in databaseNameInput) (*mcp.CallToolResult, apiclient.DatabaseResource, error) {
			database, err := run(ctx, in.Name)
			if err != nil {
				return nil, apiclient.DatabaseResource{}, fmt.Errorf("%s database %q: %w", verb, in.Name, err)
			}
			return nil, database, nil
		})
}

type createDatabaseInput struct {
	Name    string `json:"name"`
	Engine  string `json:"engine" jsonschema:"id from list_database_engines"`
	Version string `json:"version,omitempty" jsonschema:"default: the engine's default"`
}

type createDatabaseResult struct {
	Name           string `json:"name"`
	Engine         string `json:"engine"`
	Version        string `json:"version"`
	ProvisionState string `json:"provision_state,omitempty"`
}

func createDatabase(ctx context.Context, client *apiclient.Client, in createDatabaseInput) (createDatabaseResult, error) {
	if in.Version == "" {
		engines, err := client.ListDatabaseEngines(ctx)
		if err != nil {
			return createDatabaseResult{}, fmt.Errorf("list database engines: %w", err)
		}
		i := slices.IndexFunc(engines, func(e apiclient.DatabaseEngineResource) bool { return e.ID == in.Engine })
		if i < 0 {
			return createDatabaseResult{}, fmt.Errorf("unknown engine %q: call list_database_engines for the ids", in.Engine)
		}
		in.Version = engines[i].DefaultVersion
	}
	db, err := client.CreateDatabase(ctx, apiclient.DatabaseResource{Name: in.Name, Engine: in.Engine, Version: in.Version})
	if err != nil {
		return createDatabaseResult{}, fmt.Errorf("create database %q: %w", in.Name, err)
	}
	return createDatabaseResult{Name: db.Name, Engine: db.Engine, Version: db.Version, ProvisionState: db.ProvisionState}, nil
}

type databaseNameInput struct {
	Name string `json:"name"`
}
