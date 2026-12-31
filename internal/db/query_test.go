package db

import "testing"

func TestRowPlaceholders(t *testing.T) {
	cases := []struct {
		row, cols int
		want      string
	}{
		{0, 1, "($1)"},
		{0, 5, "($1, $2, $3, $4, $5)"},
		{2, 3, "($7, $8, $9)"},
		{1, 8, "($9, $10, $11, $12, $13, $14, $15, $16)"},
	}
	for _, tc := range cases {
		if got := rowPlaceholders(tc.row, tc.cols); got != tc.want {
			t.Fatalf("rowPlaceholders(%d, %d) = %q, want %q", tc.row, tc.cols, got, tc.want)
		}
	}
}
