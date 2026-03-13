package db

import "testing"

func TestResolveMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sqlText  string
		mode     Mode
		expected Mode
	}{
		{name: "select auto", sqlText: "SELECT 1", mode: ModeAuto, expected: ModeQuery},
		{name: "with auto", sqlText: "WITH cte AS (SELECT 1 AS id) SELECT * FROM cte", mode: ModeAuto, expected: ModeQuery},
		{name: "exec auto", sqlText: "EXEC dbo.TestProc", mode: ModeAuto, expected: ModeQuery},
		{name: "update auto", sqlText: "UPDATE dbo.Test SET Name = 'x'", mode: ModeAuto, expected: ModeExec},
		{name: "forced query", sqlText: "DELETE FROM dbo.Test", mode: ModeQuery, expected: ModeQuery},
		{name: "forced exec", sqlText: "SELECT 1", mode: ModeExec, expected: ModeExec},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := ResolveMode(test.sqlText, test.mode); got != test.expected {
				t.Fatalf("ResolveMode(%q, %q) = %q, want %q", test.sqlText, test.mode, got, test.expected)
			}
		})
	}
}
