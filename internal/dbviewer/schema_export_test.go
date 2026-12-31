package dbviewer

import "testing"

func exportFixture() ([]SchemaNode, []ForeignKey) {
	nodes := []SchemaNode{{Name: "public", Tables: []Table{
		{Name: "users", Kind: "table", Columns: []Column{{Name: "id", Type: "integer", PrimaryKey: true}}},
		{Name: "order lines|x", Kind: "table", Columns: []Column{
			{Name: "user id", Type: "integer", Nullable: true, Default: "'s3cret'"},
		}},
	}}}
	fks := []ForeignKey{{Name: "fk_user", Schema: "public", Table: "order lines|x", Columns: []string{"user id"}, RefSchema: "public", RefTable: "users", RefColumns: []string{"id"}}}
	return nodes, fks
}

func TestSchemaExportGolden(t *testing.T) {
	nodes, fks := exportFixture()
	wantMD := "# Schema of shop\n" +
		"\n## public.users (table)\n\n| Column | Type | Nullable | Key |\n| --- | --- | --- | --- |\n| id | integer | no | PK |\n" +
		"\n## public.order lines\\|x (table)\n\n| Column | Type | Nullable | Key |\n| --- | --- | --- | --- |\n| user id | integer | yes |  |\n" +
		"\nForeign keys:\n\n- fk_user: (user id) references public.users (id)\n"
	if got := SchemaMarkdown("shop", nodes, fks); got != wantMD {
		t.Errorf("markdown:\n%q\nwant\n%q", got, wantMD)
	}
	wantMermaid := "erDiagram\n" +
		"    t1[\"public.users\"] {\n        integer id PK\n    }\n" +
		"    t2[\"public.order lines#124;x\"] {\n        integer user_id FK \"user id\"\n    }\n" +
		"    t2 }o--|| t1 : \"fk_user\"\n"
	if got := SchemaMermaid(nodes, fks); got != wantMermaid {
		t.Errorf("mermaid:\n%q\nwant\n%q", got, wantMermaid)
	}
}
