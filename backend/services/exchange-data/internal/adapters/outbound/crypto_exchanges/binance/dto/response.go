package dto

import "time"

type ExchangePrice struct {
	Symbol string `json:"symbol"`
	Price  string `json:"price"`
}

type BinanceHistoricData struct {
	Time  time.Time `json:"time"`
	Open  string    `json:"open"`
	Close string    `json:"close"`
	High  string    `json:"high"`
	Low   string    `json:"low"`
}
