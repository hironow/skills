package sourcegate

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestShellSQL(t *testing.T) {
	for _, tc := range []struct{ lang, file, code string }{
		{"ts", "app.ts", "export const q = `SELECT CURRENT_TIMESTAMP`"},
		{"js", "app.js", "const q = 'SELECT NOW()'"},
		{"python", "app.py", "q = \"\"\"SELECT CASE WHEN n THEN 1 END\"\"\""},
		{"rust", "app.rs", "fn read() { let q = r#\"SELECT * FROM items WHERE n != 2\"#; }"},
	} {
		r, err := Run(fstest.MapFS{tc.file: {Data: []byte(tc.code)}, "core/" + tc.file: {}},
			tc.lang, []string{"core"}, []string{tc.file}, nil, nil)
		if err != nil || r.ShellDecisions != 1 || !strings.Contains(strings.Join(r.Problems, "\n"), "\tsql ") {
			t.Errorf("%s: %+v, %v", tc.lang, r, err)
		}
	}
}

func TestSourceSQLIgnoresDynamicAndQuotedMarkers(t *testing.T) {
	for _, tc := range []struct{ lang, file, src string }{
		{"ts", "app.ts", "const a = `SELECT NOW() FROM ${table}`; const b = \"SELECT '\\\"CURRENT_TIMESTAMP\\\"'\""},
		{"js", "app.js", "const a = `SELECT 1 -- CASE WHEN`; const b = 'SELECT * FROM t ORDER BY a = b'"},
		{"python", "app.py", "q = f\"SELECT NOW() FROM {table}\"\na = r'''SELECT 'WHERE a=b' '''"},
		{"rust", "app.rs", "fn query() { let x = r##\"SELECT \\\"CURRENT_TIMESTAMP\\\"\"##; }"},
	} {
		r, err := Run(fstest.MapFS{tc.file: {Data: []byte(tc.src)}, "core/" + tc.file: {}}, tc.lang, []string{"core"}, []string{tc.file}, nil, nil)
		if err != nil || r.ShellDecisions != 0 {
			t.Errorf("%s: %+v, %v", tc.lang, r, err)
		}
	}
}
