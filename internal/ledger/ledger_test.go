package ledger_test

import (
	"math/rand/v2"
	"testing"

	boursev1 "github.com/fiston-user/bourse/gen/bourse/v1"
	"github.com/fiston-user/bourse/internal/ledger"
)



func TestFee(t *testing.T) {
	tests := []struct {
		notional, bps, want int64
	}{
		{100 * 101_25, ledger.TakerBps, 507}, 
		{100 * 101_25, ledger.MakerBps, 102}, 
		{2_000_00, ledger.TakerBps, 100},     
		{1, ledger.TakerBps, 1},              
		{0, ledger.TakerBps, 0},
	}
	for _, tt := range tests {
		if got := ledger.Fee(tt.notional, tt.bps); got != tt.want {
			t.Errorf("Fee(%d, %d) = %d, want %d", tt.notional, tt.bps, got, tt.want)
		}
	}
}



func TestPostings(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 10_000 {
		x := &boursev1.Execution{Symbol: "ACME", Kind: boursev1.EventKind_EVENT_KIND_TRADED,
			Account: "taker", MakerAccount: "maker", Side: boursev1.Side(1 + r.IntN(2)),
			Price: 1 + r.Int64N(1_000_00), Qty: 1 + r.Int64N(10_000)}
		sum := map[string]int64{}
		by := map[string]int64{} 
		for _, p := range ledger.Postings(x) {
			sum[p.Asset] += p.Amount
			by[p.Account+" "+p.Asset] += p.Amount
		}
		for asset, n := range sum {
			if n != 0 {
				t.Fatalf("%v: %s adds up to %d", x, asset, n)
			}
		}
		buyer, seller := "taker", "maker"
		if x.GetSide() == boursev1.Side_SIDE_SELL {
			buyer, seller = seller, buyer
		}
		notional, fees := x.GetPrice()*x.GetQty(), by[ledger.Fees+" USD"]
		if -by[buyer+" USD"] < notional || by[seller+" USD"] > notional || fees <= 0 ||
			by[buyer+" ACME"] != x.GetQty() || by[seller+" ACME"] != -x.GetQty() {
			t.Fatalf("%v: the postings are %v", x, by)
		}
	}
}
