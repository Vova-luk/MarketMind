package domain

import "time"

type CandleInterval time.Duration

const (
	FiveMinutes CandleInterval = CandleInterval(5 * time.Minute)
	OneHour     CandleInterval = CandleInterval(time.Hour)
	FourHours   CandleInterval = CandleInterval(4 * time.Hour)
	OneDay      CandleInterval = CandleInterval(24 * time.Hour)
)
