package market

import "errors"


type Side uint8

const (
	Buy Side = iota + 1
	Sell
)


type Type uint8

const (
	Limit  Type = iota + 1 
	Market                 
)


type TimeInForce uint8

const (
	GTC TimeInForce = iota + 1 
	IOC                        
	FOK                        
)


type Order struct {
	ID       uint64 
	ClientID string 
	Account  string
	Symbol   string
	Side     Side
	Type     Type
	TIF      TimeInForce
	Price    Price 
	Qty      Qty
	PostOnly bool 
}

var (
	ErrBadSide     = errors.New("side must be buy or sell")
	ErrBadType     = errors.New("type must be limit or market")
	ErrMarketRests = errors.New("a market order can't wait in the book")
	ErrBadTIF      = errors.New("time in force must be GTC, IOC or FOK")
	ErrLongName    = errors.New("an account or client order ID can't be longer than 64 bytes")
)


func (o Order) Validate(in Instrument) error {
	if len(o.Account) > 64 || len(o.ClientID) > 64 {
		return ErrLongName
	}
	if o.Side != Buy && o.Side != Sell {
		return ErrBadSide
	}
	if o.TIF < GTC || o.TIF > FOK {
		return ErrBadTIF
	}
	if err := in.CheckQty(o.Qty); err != nil {
		return err
	}
	switch o.Type {
	case Limit:
		if o.Price <= 0 || o.Price%in.TickSize != 0 {
			return ErrOffTick
		}
	case Market:
		if o.TIF == GTC || o.PostOnly {
			return ErrMarketRests
		}
	default:
		return ErrBadType
	}
	return nil
}


func (s Side) Opposite() Side {
	if s == Buy {
		return Sell
	}
	return Buy
}


func (o Order) CanTake(p Price) bool {
	if o.Type == Market {
		return true
	}
	if o.Side == Buy {
		return o.Price >= p
	}
	return o.Price <= p
}
