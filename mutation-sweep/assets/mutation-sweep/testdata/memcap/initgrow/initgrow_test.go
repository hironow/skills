package initgrow

import "testing"

func TestTable(t *testing.T) {
	if len(Table) != 256 {
		t.Fatal(len(Table))
	}
}
