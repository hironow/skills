package stuck

import "testing"

func TestTable(t *testing.T) {
	if len(Table) != 48 {
		t.Fatal(len(Table))
	}
}
