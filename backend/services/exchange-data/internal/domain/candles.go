package domain

import "time"

type CandleInterval time.Duration

const (
	FiveMinutes CandleInterval = CandleInterval(5 * time.Minute)
	OneHour     CandleInterval = CandleInterval(time.Hour)
	FourHours   CandleInterval = CandleInterval(4 * time.Hour)
)

type CandleQuery struct {
	ExternalID string
	Interval   CandleInterval
	From       *time.Time // Inclusive. Nil lets the exchange look further back.
	To         time.Time  // Exclusive.
	Limit      int
}

type Candle struct {
	OpenTime    time.Time
	Open        string
	High        string
	Low         string
	Close       string
	Unconfirmed bool
}
