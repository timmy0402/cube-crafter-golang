package main

import (
	"context"
	"fmt"
	"io"
)

// maxListed is how many problems, and how many duplicates, check prints per
// table; it counts the rest.
const maxListed = 20

// check reads every source row through the same transforms as copy, writing
// nothing, and lists every row copy would stop at: the transform refuses it,
// or NOT NULL in PostgreSQL would. It lists apart the duplicates copy skips.
// It also prints the server's time zone, the row counts and the DuelMatches
// table that isn't copied. It returns the number of problems; duplicates
// aren't counted, because they don't stop copy.
func check(ctx context.Context, src source, out io.Writer) (problems int, err error) {
	tz, err := src.TimeZone(ctx)
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(out, "Server time zone: %s (DATETIME values are read as UTC)\n\n", tz)

	for _, t := range tables() {
		var total, found, dups int
		for _, err := range t.rows(ctx, src) {
			total++
			switch {
			case err == nil:
			case isDuplicate(err):
				dups++
				if dups <= maxListed {
					fmt.Fprintf(out, "  skipped: %v\n", err)
				}
			case isProblem(err):
				found++
				if found <= maxListed {
					fmt.Fprintf(out, "  %v\n", err)
				}
			default:
				return problems, err
			}
		}
		if found > maxListed {
			fmt.Fprintf(out, "  … and %d more in %s\n", found-maxListed, t.source)
		}
		if dups > maxListed {
			fmt.Fprintf(out, "  … and %d more skipped in %s\n", dups-maxListed, t.source)
		}
		fmt.Fprintf(out, "%-15s %8d rows, %d can't be copied", t.source, total, found)
		if dups > 0 {
			fmt.Fprintf(out, ", %d duplicates skipped (the lowest id is kept)", dups)
		}
		fmt.Fprintln(out)
		problems += found
	}

	n, exists, err := src.DuelMatches(ctx)
	if err != nil {
		return problems, err
	}
	if exists {
		fmt.Fprintf(out, "%-15s %8d rows, not copied (Build Plan 14.2)\n", "DuelMatches", n)
	}
	return problems, nil
}
