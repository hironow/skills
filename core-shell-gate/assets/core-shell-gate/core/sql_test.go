package core

import (
	"slices"
	"testing"
)

func TestShellSQL(t *testing.T) {
	const body = "const standalone = \"SELECT NOW()\"\nconst prefix = \"WITH c AS (SELECT 1 AS n) \"\n" +
		"const query = prefix + `SELECT * FROM c WHERE n >= $1`\n" +
		"func read() string { return query }\n"
	got := keysOf(shellSites(t, body))
	want := NewKey("app/app.go", "query", "prefix + `SELECT * FROM c WHERE n >= $1`", "sql")
	if !slices.Equal(got, []Key{NewKey("app/app.go", "standalone", `"SELECT NOW()"`, "sql"), want}) {
		t.Fatalf("SQL sites = %v, want %v", got, want)
	}
	if _, err := ParseDecisions([]byte(want.String() + "\tAtomic database guard")); err != nil {
		t.Fatal(err)
	}
}

func TestSQLDecisionTokens(t *testing.T) {
	matcher := NewSQLMatcher()
	for _, query := range []string{
		" -- preface\n select /* A */ nOw ( )",
		"WITH c AS (SELECT 1) SELECT current_timestamp FROM c",
		"INSERT INTO x SELECT CASE /* enum */ WHEN flag THEN 2 END FROM t",
		"UPDATE t SET x=1 WHERE (y < 2)",
		"DELETE FROM t WHERE id <> 0 RETURNING id",
		"SELECT 1; SELECT y FROM x WHERE y<=3",
		"MERGE INTO t USING (SELECT id FROM s WHERE x>=3) AS s ON t.id=s.id",
		"SELECT /**/ NOW()", "SELECT /* a /* /* */ */ */ NOW()", "REPLACE INTO t SELECT * FROM s WHERE value != 'x'",
		"SELECT * FROM x WHERE n>1", "SELECT * FROM x WHERE n=1", "SELECT $1, NOW()", "SELECT col$ FROM x WHERE n=1",
		"SELECT $q$ text $q$ FROM x WHERE n=1",
	} {
		if !matcher.HasDecision(query) {
			t.Errorf("missed %q", query)
		}
	}
	for _, query := range []string{
		"", "-- now()\n/* current_timestamp */", "current_timestamp", "error: SELECT NOW()",
		"select 'it''s CASE WHEN', \"NOW\", [CURRENT_TIMESTAMP], `CURRENT_TIMESTAMP`",
		"SELECT $tag$ WHERE x=1 $tag$, $$ CURRENT_TIMESTAMP $$",
		"SELECT $tag$ NOW()", "SELECT tag_now(), current_timestamped",
		"SELECT CASE 'ignored' WHEN flag THEN 1 END FROM t",
		"SELECT foo(1), NOW(3) FROM t WHERE flag ORDER BY a = b",
		"SELECT 1 FROM a JOIN b ON a.id=b.id",
		"SELECT * FROM t WHERE EXISTS(SELECT a=b FROM s JOIN u ON s.id=u.id)",
		"SELECT (SELECT a FROM s WHERE flag), a=b FROM t",
		"SELECT 1; ordinary prose WHERE a=b", "UPDATE t SET n = 2",
		"SELECT 1 /* WHERE n=1 */ -- NOW()", "SELECT 1 /* outer /* inner */ NOW() */", "SELECT 1 /* unfinished", "SELECT ) CURRENT_TIMESTAMP",
	} {
		if matcher.HasDecision(query) {
			t.Errorf("unexpected finding for %q", query)
		}
	}
}
