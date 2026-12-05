

package ledger

import (
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	boursev1 "github.com/Zyrexam/Bourse/internal/gen/bourse"
)



const (
	Bank = "bank"
	Fees = "exchange:fees"
)


const Cash = "USD"


type Posting struct {
	Account string
	Asset   string
	Amount  int64
}


const (
	TakerBps = 5 
	MakerBps = 1 
)


func Fee(notional, bps int64) int64 {
	return (notional*bps + 9_999) / 10_000
}



func Postings(x *boursev1.Execution) []Posting {
	if x.GetKind() != boursev1.EventKind_EVENT_KIND_TRADED {
		return nil
	}
	notional := x.GetPrice() * x.GetQty()
	buyer, buyerFee := x.GetAccount(), Fee(notional, TakerBps)
	seller, sellerFee := x.GetMakerAccount(), Fee(notional, MakerBps)
	if x.GetSide() == boursev1.Side_SIDE_SELL {
		buyer, seller = seller, buyer
		buyerFee, sellerFee = sellerFee, buyerFee
	}
	return []Posting{
		{buyer, Cash, -notional - buyerFee},
		{seller, Cash, notional - sellerFee},
		{Fees, Cash, buyerFee + sellerFee},
		{seller, x.GetSymbol(), -x.GetQty()},
		{buyer, x.GetSymbol(), x.GetQty()},
	}
}


const (
	Executions = "executions"
	Deposits   = "deposits"
)


type Event struct {
	Stream    string 
	Seq       uint64 
	Time      time.Time
	Execution *boursev1.Execution 
	Postings  []Posting
}


func Decode(r *kgo.Record) (Event, error) {
	if r.Topic == Deposits {
		d := &boursev1.Deposit{}
		if err := proto.Unmarshal(r.Value, d); err != nil {
			return Event{}, err
		}
		
		return FromDeposit(uint64(r.Offset)+1, r.Timestamp, d), nil
	}
	x := &boursev1.Execution{}
	if err := proto.Unmarshal(r.Value, x); err != nil {
		return Event{}, err
	}
	return FromExecution(x), nil
}


func FromExecution(x *boursev1.Execution) Event {
	return Event{Stream: x.GetSymbol(), Seq: x.GetSeq(), Time: time.Unix(0, x.GetTime()).UTC(),
		Execution: x, Postings: Postings(x)}
}


func FromDeposit(seq uint64, at time.Time, d *boursev1.Deposit) Event {
	return Event{Stream: Deposits, Seq: seq, Time: at, Postings: []Posting{
		{Bank, d.GetAsset(), -d.GetAmount()},
		{d.GetAccount(), d.GetAsset(), d.GetAmount()},
	}}
}
