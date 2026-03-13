package db

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

type Explorer struct {
	Database string       `json:"database"`
	Schemas  []SchemaNode `json:"schemas"`
}

type SchemaNode struct {
	Name       string       `json:"name"`
	Tables     []ObjectNode `json:"tables"`
	Views      []ObjectNode `json:"views"`
	Procedures []ObjectNode `json:"procedures"`
}

type ObjectNode struct {
	Schema string     `json:"schema"`
	Name   string     `json:"name"`
	Type   ObjectType `json:"type"`
}

type ObjectType string

const (
	ObjectTypeTable     ObjectType = "table"
	ObjectTypeView      ObjectType = "view"
	ObjectTypeProcedure ObjectType = "procedure"
)

func LoadExplorer(ctx context.Context, db *sql.DB, database string) (Explorer, error) {
	databaseName := strings.TrimSpace(database)
	if databaseName == "" {
		current, err := currentDatabase(ctx, db)
		if err != nil {
			return Explorer{}, err
		}
		databaseName = current
	}

	rows, err := db.QueryContext(ctx, `
SELECT
    s.name AS schema_name,
    o.name AS object_name,
    CASE o.type
        WHEN 'U' THEN 'table'
        WHEN 'V' THEN 'view'
        WHEN 'P' THEN 'procedure'
    END AS object_type
FROM sys.objects o
JOIN sys.schemas s ON s.schema_id = o.schema_id
WHERE o.is_ms_shipped = 0
  AND o.type IN ('U', 'V', 'P')
ORDER BY
    s.name,
    CASE o.type
        WHEN 'U' THEN 1
        WHEN 'V' THEN 2
        WHEN 'P' THEN 3
        ELSE 9
    END,
    o.name;
`)
	if err != nil {
		return Explorer{}, fmt.Errorf("load object explorer: %w", err)
	}
	defer rows.Close()

	schemaMap := make(map[string]*SchemaNode)
	for rows.Next() {
		var schemaName string
		var objectName string
		var objectType string
		if err := rows.Scan(&schemaName, &objectName, &objectType); err != nil {
			return Explorer{}, fmt.Errorf("scan object explorer row: %w", err)
		}

		node, ok := schemaMap[schemaName]
		if !ok {
			node = &SchemaNode{Name: schemaName}
			schemaMap[schemaName] = node
		}

		object := ObjectNode{
			Schema: schemaName,
			Name:   objectName,
			Type:   ObjectType(objectType),
		}

		switch object.Type {
		case ObjectTypeTable:
			node.Tables = append(node.Tables, object)
		case ObjectTypeView:
			node.Views = append(node.Views, object)
		case ObjectTypeProcedure:
			node.Procedures = append(node.Procedures, object)
		}
	}

	if err := rows.Err(); err != nil {
		return Explorer{}, fmt.Errorf("iterate object explorer rows: %w", err)
	}

	schemas := make([]SchemaNode, 0, len(schemaMap))
	for _, schema := range schemaMap {
		sortObjects(schema.Tables)
		sortObjects(schema.Views)
		sortObjects(schema.Procedures)
		schemas = append(schemas, *schema)
	}

	sort.Slice(schemas, func(i, j int) bool {
		return strings.ToLower(schemas[i].Name) < strings.ToLower(schemas[j].Name)
	})

	return Explorer{
		Database: databaseName,
		Schemas:  schemas,
	}, nil
}

func currentDatabase(ctx context.Context, db *sql.DB) (string, error) {
	var databaseName string
	if err := db.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&databaseName); err != nil {
		return "", fmt.Errorf("read current database: %w", err)
	}
	return databaseName, nil
}

func (o ObjectNode) FullName() string {
	return fmt.Sprintf("[%s].[%s]", escapeIdentifier(o.Schema), escapeIdentifier(o.Name))
}

func (o ObjectNode) QueryTemplate() string {
	switch o.Type {
	case ObjectTypeProcedure:
		return fmt.Sprintf("EXEC %s", o.FullName())
	default:
		return fmt.Sprintf("SELECT TOP 100 *\nFROM %s", o.FullName())
	}
}

func sortObjects(items []ObjectNode) {
	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
}

func escapeIdentifier(value string) string {
	return strings.ReplaceAll(value, "]", "]]")
}
