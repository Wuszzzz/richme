package pixiucore

import (
	"context"
	"errors"
	"testing"
)

func TestFuturesTradeProductRevisionAndHistoricalManualFee(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := typedAccount(t, s, 24)
	p := catalog(t, s, "ProductFutures", map[string]any{"ProductFuturesCode": "QA", "ProductFuturesName": "合成品种", "ProductFuturesQuantity": 10, "ProductFuturesMargin": .08, "ProductFuturesFee": 1.5, "ProductFuturesFeeTypeID": 0})
	old := int64(1)
	op := Operation{Kind: "futures_open", Account: a, Object: p, Quantity: "2", Price: "100", Margin: "0.08", Fee: "3", Date: "2025-01-01", Expiry: "2025-12-31", ProductRevision: &old}
	if _, e := s.SaveCatalog(ctx, "ProductFutures", p, map[string]any{"ProductFuturesFee": 2}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, e := s.WriteOperation(ctx, op, "", "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale product parameters accepted", e)
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&count)
	if count != 0 {
		t.Fatal("failed trade was partially saved")
	}
	current := int64(2)
	op.ProductRevision = &current
	tid := operation(t, s, op)
	balance(t, s, a, -3)
	if _, e := s.SaveCatalog(ctx, "ProductFutures", p, map[string]any{"ProductFuturesFee": 5, "ProductFuturesMargin": .12}, "test", 2); e != nil {
		t.Fatal(e)
	}
	current = 3
	op.Revision = 1
	if _, e := s.WriteOperation(ctx, op, tid, "test"); e != nil {
		t.Fatal(e)
	}
	var fee, margin float64
	s.DB.QueryRow("SELECT Fee,Margin FROM TransFutures WHERE TransID=? AND isDeleted=0", tid).Scan(&fee, &margin)
	if fee != 3 || margin != .08 {
		t.Fatal("editing history replaced actual fee or margin with new defaults", fee, margin)
	}
	balance(t, s, a, -3)
}

func TestFuturesNotionalAndMarginDecimalBoundaries(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 24)
	p := catalog(t, s, "ProductFutures", map[string]any{"ProductFuturesCode": "HALF", "ProductFuturesName": "分边界", "ProductFuturesQuantity": 1, "ProductFuturesMargin": .5, "ProductFuturesFee": 0})
	id := operation(t, s, Operation{Kind: "futures_open", Account: a, Object: p, Quantity: "1", Price: "1.005", Margin: "0.5", Fee: "0", Date: "2025-01-01", Expiry: "2025-12-31"})
	var amount, margin float64
	s.DB.QueryRow("SELECT Amount,MarginAmount FROM TransFutures WHERE TransID=? AND isDeleted=0", id).Scan(&amount, &margin)
	if amount != 1.01 || margin != .51 {
		t.Fatal("decimal half-cent rounding or calculation order changed", amount, margin)
	}
}
