package openwrt

import (
	"context"
	"fmt"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
)

// InspectNFTables returns the report and table presence from the same query.
func InspectNFTables(ctx context.Context, tableName string, unsafe bool) (string, bool, error) {
	if tableName == "" {
		tableName = defaults.NFTableName
	}
	raw, exists, err := nftables.ListTableJSON(ctx, tableName)
	if err != nil {
		return "", false, err
	}
	if !exists {
		return fmt.Sprintf("Table inet %s: not present\n", tableName), false, nil
	}
	out, err := formatNFTablesJSON(tableName, raw, unsafe)
	if err != nil {
		return "", true, err
	}
	if unsafe {
		text, textExists, textErr := nftables.ListTableText(ctx, tableName, true)
		var b strings.Builder
		b.WriteString(out)
		b.WriteString("\nRule expressions (terse):\n")
		switch {
		case textErr != nil:
			fmt.Fprintf(&b, "  error: %v\n", textErr)
		case !textExists:
			b.WriteString("  (table disappeared)\n")
		default:
			b.WriteString(strings.TrimRight(text, "\n"))
			b.WriteByte('\n')
		}
		return b.String(), true, nil
	}
	return out, true, nil
}
