package xlsx

import (
	"path/filepath"
	"testing"
)

func TestColumnIndexAndRef(t *testing.T) {
	cases := []struct {
		idx  int
		name string
	}{
		{0, "A"},
		{25, "Z"},
		{26, "AA"},
		{27, "AB"},
		{51, "AZ"},
		{52, "BA"},
		{701, "ZZ"},
		{702, "AAA"},
	}
	for _, tc := range cases {
		if got := ColumnIndexToName(tc.idx); got != tc.name {
			t.Errorf("ColumnIndexToName(%d) = %q, want %q", tc.idx, got, tc.name)
		}
		if got := CellRefToColIndex(tc.name + "42"); got != tc.idx {
			t.Errorf("CellRefToColIndex(%q) = %d, want %d", tc.name+"42", got, tc.idx)
		}
	}
}

func TestWriteAndReadSheetRoundTrip(t *testing.T) {
	out := filepath.Join(t.TempDir(), "orders.xlsx")
	headers := []string{"id", "customer", "total", "active", "notes"}
	rows := [][]any{
		{int64(1), "Alice & Co <test>", 129.5, true, nil},
		{int64(2), "Bob", 42, false, "line1\nline2"},
	}
	if err := WriteSheetFile(out, "Orders:2026/Q4", headers, rows); err != nil {
		t.Fatalf("WriteSheetFile: %v", err)
	}

	gotRows, sheetNames, err := ReadSheet(out, 0)
	if err != nil {
		t.Fatalf("ReadSheet: %v", err)
	}
	if len(sheetNames) != 1 || sheetNames[0] != "Orders_2026_Q4" {
		t.Fatalf("unexpected sheetNames: %v", sheetNames)
	}
	if len(gotRows) != 3 {
		t.Fatalf("got %d rows, want 3", len(gotRows))
	}
	if gotRows[0][1] != "customer" || gotRows[1][1] != "Alice & Co <test>" || gotRows[1][3] != "true" || gotRows[1][4] != "" {
		t.Fatalf("unexpected row 1: %#v", gotRows[1])
	}
	if gotRows[2][0] != "2" || gotRows[2][3] != "false" || gotRows[2][4] != "line1\nline2" {
		t.Fatalf("unexpected row 2: %#v", gotRows[2])
	}
}
