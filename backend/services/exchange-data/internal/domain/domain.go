package domain

import "time"

type Market struct {
	Exchange       string
	Cryptocurrency []Cryptocurrency
	ReceivedAt     time.Time
}

type Cryptocurrency struct {
	Symbol string
	Price  string
	Error  string
}

type Instrument struct {
	ExternalID string
	BaseAsset  string
	QuoteAsset string
}

type CandlesQuery struct {
	Symbol    string
	Interval  string
	Limit     int
	StartTime *time.Time
}

type Candle struct {
	Time        time.Time
	Open        string
	High        string
	Low         string
	Close       string
	Unconfirmed bool
}
