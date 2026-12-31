package db

import (
	"fmt"
	"strings"
)

// rowPlaceholders returns the positional bind list for one row of a
// multi-row INSERT, e.g. row 1 with 3 columns gives "($4, $5, $6)".
func rowPlaceholders(row, columns int) string {
	params := make([]string, columns)
	for col := 0; col < columns; col++ {
		params[col] = fmt.Sprintf("$%d", row*columns+col+1)
	}
	return "(" + strings.Join(params, ", ") + ")"
}
