package journal

import (
	"encoding/binary"
	"errors"

	"github.com/fiston-user/bourse/internal/market"
)


type Entry struct {
	Seq    uint64
	Time   int64 // UTC nanoseconds; replay reads this, never the clock
	Symbol string
	Cancel uint64
	Order  market.Order
}


const (
	kindOrder  = 1
	kindCancel = 2
)


func (e *Entry) AppendBinary(b []byte) ([]byte, error) {
	b = binary.LittleEndian.AppendUint64(b, e.Seq)
	b = binary.LittleEndian.AppendUint64(b, uint64(e.Time))
	if e.Cancel != 0 {
		b = append(b, kindCancel)
		b = appendString(b, e.Symbol)
		b = binary.LittleEndian.AppendUint64(b, e.Cancel)
		return appendString(b, e.Order.Account), nil
	}
	o := &e.Order
	var postOnly byte
	if o.PostOnly {
		postOnly = 1
	}
	b = append(b, kindOrder)
	b = appendString(b, e.Symbol)
	b = append(b, byte(o.Side), byte(o.Type), byte(o.TIF), postOnly)
	b = binary.LittleEndian.AppendUint64(b, uint64(o.Price))
	b = binary.LittleEndian.AppendUint64(b, uint64(o.Qty))
	b = appendString(b, o.Account)
	return appendString(b, o.ClientID), nil
}


func appendString(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}


var errEntry = errors.New("not a valid entry")


func (e *Entry) UnmarshalBinary(b []byte) error {
	d := decoder{b: b}
	*e = Entry{Seq: d.u64(), Time: int64(d.u64())}
	kind := d.u8()
	e.Symbol = d.str()
	switch kind {
	case kindCancel:
		e.Cancel = d.u64()
		if e.Cancel == 0 {
			d.bad = true
		}
		e.Order.Account = d.str()
	case kindOrder:
		o := &e.Order
		o.Symbol = e.Symbol 
		o.Side, o.Type, o.TIF = market.Side(d.u8()), market.Type(d.u8()), market.TimeInForce(d.u8())
		o.PostOnly = d.u8() == 1
		o.Price, o.Qty = market.Price(d.u64()), market.Qty(d.u64())
		o.Account, o.ClientID = d.str(), d.str()
	default:
		d.bad = true
	}
	if d.bad || len(d.b) > 0 {
		return errEntry
	}
	return nil
}


type decoder struct {
	b   []byte
	bad bool
}

func (d *decoder) u8() byte {
	if len(d.b) < 1 {
		d.bad = true
		return 0
	}
	v := d.b[0]
	d.b = d.b[1:]
	return v
}

func (d *decoder) u64() uint64 {
	if len(d.b) < 8 {
		d.bad = true
		return 0
	}
	v := binary.LittleEndian.Uint64(d.b)
	d.b = d.b[8:]
	return v
}

func (d *decoder) str() string {
	n, k := binary.Uvarint(d.b)
	if k <= 0 || n > uint64(len(d.b)-k) {
		d.bad = true
		return ""
	}
	s := string(d.b[k : k+int(n)])
	d.b = d.b[k+int(n):]
	return s
}
