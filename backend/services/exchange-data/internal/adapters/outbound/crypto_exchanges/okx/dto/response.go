package dto

import "time"

type ExchangePrice struct {
	Symbol string `json:"instId"`
	Price  string `json:"last"`
}

type TickersResponse struct {
	Code    string          `json:"code"`
	Message string          `json:"msg"`
	Data    []ExchangePrice `json:"data"`
}

type OKXHistoricData struct {
	Time        time.Time `json:"time"`
	Open        string    `json:"open"`
	High        string    `json:"high"`
	Low         string    `json:"low"`
	Close       string    `json:"close"`
	Unconfirmed bool      `json:"-"`
}
