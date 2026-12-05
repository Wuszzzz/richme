package pixiucore

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
)

func TestFuturesDailyClearingMarginAndUndo(t *testing.T) {
	for _, direction := range []int{0, 1} {
		t.Run(map[int]string{0: "long", 1: "short"}[direction], func(t *testing.T) {
			ctx := context.Background()
			s := fixture(t)
			a := typedAccount(t, s, 24)
			prod := catalog(t, s, "ProductFutures", map[string]any{"ProductFuturesCode": "TEST", "ProductFuturesName": "合约", "ProductFuturesQuantity": 10, "ProductFuturesMargin": .1})
			inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "期初", "SubjectType": 1})
			operation(t, s, Operation{Kind: "income", Account: a, Category: inc, Amount: "10000", Date: "2026-01-01"})
			opening := operation(t, s, Operation{Kind: "futures_open", Account: a, Object: prod, Expiry: "2026-12-31", Date: "2026-01-02", Quantity: "2", Price: "100", Margin: "0.1", Fee: "1", Direction: direction})
			view, e := s.FuturesWorkspace(ctx, a)
			if e != nil {
				t.Fatal(e)
			}
			price := "110"
			if direction == 1 {
				price = "90"
			}
			req := FuturesSettlement{Kind: "settlement", Object: prod, Expiry: "2026-12-31", Direction: direction, Date: "2026-01-03", Price: price, Margin: "0.1", Version: view["version"].(string), RequestID: "settle"}
			id, e := s.SettleFutures(ctx, a, "test", "2026-01-03", req)
			if e != nil {
				t.Fatal(e)
			}
			again, e := s.SettleFutures(ctx, a, "test", "2026-01-03", req)
			if e != nil || again != id {
				t.Fatal(again, e)
			}
			balance(t, s, a, 10199)
			view, e = s.FuturesWorkspace(ctx, a)
			if e != nil {
				t.Fatal(e)
			}
			positions := view["positions"].([]map[string]any)
			if len(positions) != 1 || number(positions[0]["Quantity"]) != 2 || math.Abs(number(positions[0]["Price"])-numberText(price)) > 1e-6 {
				t.Fatal(positions)
			}
			history := view["history"].([]map[string]any)
			if len(history) != 1 || number(history[0]["settled_profit"]) != 200 {
				t.Fatal(history)
			}
			if _, e = s.SettleFutures(ctx, a, "test", "2026-01-03", FuturesSettlement{Kind: "settlement", Object: prod, Expiry: req.Expiry, Direction: direction, Date: req.Date, Price: price, Margin: ".1", Version: req.Version}); !errors.Is(e, ErrConflict) {
				t.Fatal("stale clearing accepted", e)
			}
			if e = s.DeleteOperation(ctx, opening, "test", 1); e == nil {
				t.Fatal("deleted history before clearing")
			}
			if _, e = s.WriteOperation(ctx, Operation{Kind: "futures_open", Account: a, Object: prod, Expiry: req.Expiry, Direction: direction, Date: "2026-01-01", Quantity: "1", Price: "100", Margin: "0.1"}, "", "test"); e == nil {
				t.Fatal("backdated trade before clearing")
			}
			synthetic := history[0]["open_id"].(string)
			if e = s.DeleteOperation(ctx, synthetic, "test", 1); e == nil {
				t.Fatal("deleted settlement leg")
			}
			marginReq := req
			marginReq.Kind = "margin"
			marginReq.Date = "2026-01-04"
			marginReq.Margin = "0.2"
			marginReq.Version = view["version"].(string)
			marginReq.RequestID = "margin"
			marginID, e := s.SettleFutures(ctx, a, "test", "2026-01-04", marginReq)
			if e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, 10199)
			view, e = s.FuturesWorkspace(ctx, a)
			if e != nil {
				t.Fatal(e)
			}
			positions = view["positions"].([]map[string]any)
			wantMargin := numberText(price) * 2 * 10 * .2
			if number(positions[0]["MarginAmount"]) != wantMargin {
				t.Fatal(positions)
			}
			if e = s.UndoFuturesSettlement(ctx, a, id, "test", view["version"].(string), ""); e == nil {
				t.Fatal("nonlast clearing undone")
			}
			// A locked closing leg must roll back deletion of the opening leg.
			if e = s.InitializeStatuses(ctx, "test"); e != nil {
				t.Fatal(e)
			}
			key, e := s.SaveStatus(ctx, "", "test", TransactionStatus{Name: "锁定", Color: "#112233", Editable: false})
			if e != nil {
				t.Fatal(e)
			}
			var status int
			_ = s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", key).Scan(&status)
			history = view["history"].([]map[string]any)
			closing := history[0]["close_id"].(string)
			if e = s.SetTransactionStatus(ctx, closing, "test", status, 1, ""); e != nil {
				t.Fatal(e)
			}
			view, _ = s.FuturesWorkspace(ctx, a)
			if e = s.UndoFuturesSettlement(ctx, a, marginID, "test", view["version"].(string), ""); e == nil {
				t.Fatal("locked clearing undone")
			}
			balance(t, s, a, 10199)
			if e = s.SetTransactionStatus(ctx, closing, "test", 0, 2, ""); e != nil {
				t.Fatal(e)
			}
			view, _ = s.FuturesWorkspace(ctx, a)
			if e = s.UndoFuturesSettlement(ctx, a, marginID, "test", view["version"].(string), "undo-margin"); e != nil {
				t.Fatal(e)
			}
			if e = s.UndoFuturesSettlement(ctx, a, marginID, "test", view["version"].(string), "undo-margin"); e != nil {
				t.Fatal(e)
			}
			view, _ = s.FuturesWorkspace(ctx, a)
			if e = s.UndoFuturesSettlement(ctx, a, id, "test", view["version"].(string), "undo-clearing"); e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, 9999)
			if _, e = s.SettleFutures(ctx, a, "test", "2026-01-03", req); !errors.Is(e, ErrConflict) {
				t.Fatal("replayed undone clearing", e)
			}
			view, _ = s.FuturesWorkspace(ctx, a)
			req.Version = view["version"].(string)
			req.RequestID = "new-clearing"
			if _, e = s.SettleFutures(ctx, a, "test", "2026-01-03", req); e != nil {
				t.Fatal(e)
			}
			closePrice := "120"
			if direction == 1 {
				closePrice = "80"
			}
			operation(t, s, Operation{Kind: "futures_close", Account: a, Object: prod, Expiry: req.Expiry, Direction: direction, Date: "2026-01-05", Quantity: "1", Price: closePrice, Fee: "2"})
			balance(t, s, a, 10297)
			snap, e := s.Export(ctx)
			if e != nil {
				t.Fatal(e)
			}
			dest, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
			if e != nil {
				t.Fatal(e)
			}
			defer dest.DB.Close()
			if _, e = dest.Import(ctx, snap, "restored"); e != nil {
				t.Fatal(e)
			}
			view, e = dest.FuturesWorkspace(ctx, a)
			if e != nil || len(view["positions"].([]map[string]any)) != 1 || view["history"].([]map[string]any)[0]["actor"] != "restored" {
				t.Fatal(view, e)
			}
			balance(t, dest, a, 10297)
		})
	}
}
func numberText(s string) float64 { v, _ := positiveDecimal(s); return v }
