// check-nav checks the configured public published-NAV adapter without importing
// prices into a book or sending any private holdings data.
package main

import (
	"context"
	"encoding/json"
	"local/ledger/internal/pixiucore"
	"log"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: check-nav <six-digit-public-fund-code>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	prices, e := (pixiucore.EastmoneyNAV{}).History(ctx, os.Args[1])
	if e != nil {
		log.Fatal(e)
	}
	latest := prices[0]
	for _, p := range prices {
		if p.Date > latest.Date {
			latest = p
		}
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"source": "eastmoney_published_nav", "records": len(prices), "latest": latest})
}
