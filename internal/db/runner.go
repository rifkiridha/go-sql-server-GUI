package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"go-sql-server-gui/internal/config"

	_ "github.com/denisenkom/go-mssqldb"
)

type Mode string

const (
	ModeAuto  Mode = "auto"
	ModeQuery Mode = "query"
	ModeExec  Mode = "exec"
)

type ExecutionResult struct {
	Mode         Mode          `json:"mode"`
	ResultSets   []ResultSet   `json:"result_sets"`
	RowsAffected int64         `json:"rows_affected"`
	Messages     []string      `json:"messages"`
	Duration     time.Duration `json:"duration"`
}

type ResultSet struct {
	Name    string     `json:"name"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

func Connect(ctx context.Context, cfg config.DBConfig) (*sql.DB, error) {
	db, err := sql.Open("sqlserver", cfg.ConnectionString())
	if err != nil {
		return nil, fmt.Errorf("open SQL Server connection: %w", err)
	}

	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetMaxIdleConns(2)
	db.SetMaxOpenConns(4)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping SQL Server: %w", err)
	}

	return db, nil
}

func Run(ctx context.Context, db *sql.DB, sqlText string, mode Mode) (ExecutionResult, error) {
	sqlText = strings.TrimSpace(sqlText)
	if sqlText == "" {
		return ExecutionResult{}, fmt.Errorf("empty SQL input")
	}

	started := time.Now()
	result := ExecutionResult{
		Mode: resolveMode(sqlText, mode),
	}

	switch result.Mode {
	case ModeExec:
		rowsAffected, err := runExec(ctx, db, sqlText)
		result.Duration = time.Since(started)
		result.RowsAffected = rowsAffected
		if err != nil {
			return result, err
		}
		result.Messages = append(result.Messages, fmt.Sprintf("Execution completed. Rows affected: %d", rowsAffected))
	default:
		resultSets, totalRows, err := runQuery(ctx, db, sqlText)
		result.Duration = time.Since(started)
		if err != nil {
			return result, err
		}
		result.ResultSets = resultSets
		result.Messages = append(result.Messages,
			fmt.Sprintf("Query completed in %s.", result.Duration.Round(time.Millisecond)),
			fmt.Sprintf("Result sets: %d. Total rows: %d.", len(resultSets), totalRows),
		)
	}

	return result, nil
}

func ResolveMode(sqlText string, requested Mode) Mode {
	return resolveMode(sqlText, requested)
}

func resolveMode(sqlText string, requested Mode) Mode {
	switch requested {
	case ModeQuery, ModeExec:
		return requested
	default:
		switch firstKeyword(sqlText) {
		case "select", "with", "exec", "execute":
			return ModeQuery
		default:
			return ModeExec
		}
	}
}

func firstKeyword(sqlText string) string {
	lines := strings.Split(sqlText, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}

		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}

		return strings.ToLower(strings.Trim(fields[0], "();"))
	}
	return ""
}

func runExec(ctx context.Context, db *sql.DB, sqlText string) (int64, error) {
	result, err := db.ExecContext(ctx, sqlText)
	if err != nil {
		return 0, fmt.Errorf("exec SQL: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return 0, nil
	}

	return rowsAffected, nil
}

func runQuery(ctx context.Context, db *sql.DB, sqlText string) ([]ResultSet, int, error) {
	rows, err := db.QueryContext(ctx, sqlText)
	if err != nil {
		return nil, 0, fmt.Errorf("query SQL: %w", err)
	}
	defer rows.Close()

	resultSets := make([]ResultSet, 0)
	totalRows := 0
	resultSetIndex := 0

	for {
		columns, err := rows.Columns()
		if err != nil {
			return nil, totalRows, fmt.Errorf("read columns: %w", err)
		}

		if len(columns) > 0 {
			resultSetIndex++
			resultSet, rowCount, err := collectResultSet(rows, columns, resultSetIndex)
			if err != nil {
				return nil, totalRows, err
			}
			totalRows += rowCount
			resultSets = append(resultSets, resultSet)
		}

		if !rows.NextResultSet() {
			break
		}
	}

	if err := rows.Err(); err != nil {
		return nil, totalRows, fmt.Errorf("iterate rows: %w", err)
	}

	return resultSets, totalRows, nil
}

func collectResultSet(rows *sql.Rows, columns []string, index int) (ResultSet, int, error) {
	resultSet := ResultSet{
		Name:    fmt.Sprintf("Result %d", index),
		Columns: columns,
		Rows:    make([][]string, 0),
	}

	values := make([]any, len(columns))
	valuePtrs := make([]any, len(columns))
	for i := range values {
		valuePtrs[i] = &values[i]
	}

	rowCount := 0
	for rows.Next() {
		if err := rows.Scan(valuePtrs...); err != nil {
			return ResultSet{}, rowCount, fmt.Errorf("scan row: %w", err)
		}

		formatted := make([]string, len(columns))
		for i := range columns {
			formatted[i] = formatValue(values[i])
		}

		resultSet.Rows = append(resultSet.Rows, formatted)
		rowCount++
	}

	if err := rows.Err(); err != nil {
		return ResultSet{}, rowCount, fmt.Errorf("iterate result set: %w", err)
	}

	return resultSet, rowCount, nil
}

func formatValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return "NULL"
	case []byte:
		return string(typed)
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	default:
		return fmt.Sprint(typed)
	}
}
