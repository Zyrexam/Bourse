
package market

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)


type Price int64


type Qty int64


type Instrument struct {
	Symbol   string
	Decimals int   
	TickSize Price 
	LotSize  Qty   
}



var Listed = []Instrument{
	{Symbol: "ACME", Decimals: 2, TickSize: 1, LotSize: 1},
	{Symbol: "GLBX", Decimals: 2, TickSize: 5, LotSize: 10},
	{Symbol: "NOVA", Decimals: 2, TickSize: 1, LotSize: 1},
}

var (
	ErrBadPrice = errors.New("not a valid price")
	ErrOffTick  = errors.New("price is not a multiple of the tick size")
	ErrBadQty   = errors.New("quantity is not a positive multiple of the lot size")
)


func (in Instrument) ParsePrice(s string) (Price, error) {
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > in.Decimals {
		return 0, fmt.Errorf("%w: %q has more than %d decimals", ErrBadPrice, s, in.Decimals)
	}
	frac += strings.Repeat("0", in.Decimals-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %q", ErrBadPrice, s)
	}
	p := Price(n)
	if p%in.TickSize != 0 {
		return 0, fmt.Errorf("%w: %q", ErrOffTick, s)
	}
	return p, nil
}


func (in Instrument) FormatPrice(p Price) string {
	if in.Decimals == 0 {
		return fmt.Sprint(p)
	}
	s := fmt.Sprintf("%0*d", in.Decimals+1, p)
	cut := len(s) - in.Decimals
	return s[:cut] + "." + s[cut:]
}


func (in Instrument) CheckQty(q Qty) error {
	if q <= 0 || q%in.LotSize != 0 {
		return ErrBadQty
	}
	return nil
}
