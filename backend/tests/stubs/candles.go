package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

type candleVenue struct {
	path, symbolParam, intervalParam, cursorParam string
	inclusiveCursor                               bool
	intervals                                     map[string]time.Duration
	prices                                        [4]string
}

var candleVenues = map[string]candleVenue{
	"binance": {
		path: "/api/v3/klines", symbolParam: "symbol", intervalParam: "interval", cursorParam: "endTime",
		inclusiveCursor: true,
		intervals:       map[string]time.Duration{"5m": 5 * time.Minute, "1h": time.Hour, "4h": 4 * time.Hour, "1d": 24 * time.Hour},
		prices:          [4]string{"65000.125", "65100.25", "64900.5", "65050.75"},
	},
	"bybit": {
		path: "/v5/market/kline", symbolParam: "symbol", intervalParam: "interval", cursorParam: "end",
		inclusiveCursor: true,
		intervals:       map[string]time.Duration{"5": 5 * time.Minute, "60": time.Hour, "240": 4 * time.Hour, "D": 24 * time.Hour},
		prices:          [4]string{"66000.125", "66100.25", "65900.5", "66050.75"},
	},
	"okx": {
		path: "/api/v5/market/history-candles", symbolParam: "instId", intervalParam: "bar", cursorParam: "after",
		intervals: map[string]time.Duration{"5m": 5 * time.Minute, "1H": time.Hour, "4H": 4 * time.Hour, "1Dutc": 24 * time.Hour},
		prices:    [4]string{"67000.125", "67100.25", "66900.5", "67050.75"},
	},
}

type candleMarket struct {
	exchange string
	symbol   string
}

type candleHistory struct {
	StartMS     int64 `json:"start_ms"`
	EndMS       int64 `json:"end_ms"`
	Unavailable bool  `json:"unavailable"`
}

type candleRequest struct {
	Interval string `json:"interval"`
	BeforeMS int64  `json:"before_ms"`
	Limit    int    `json:"limit"`
}

type candleFixture struct {
	history  candleHistory
	requests []candleRequest
}

type candleStub struct {
	mu       sync.Mutex
	fixtures map[candleMarket]*candleFixture
}

func registerCandleHistory(mux *http.ServeMux) {
	stub := &candleStub{fixtures: make(map[candleMarket]*candleFixture)}
	mux.HandleFunc("PUT /candle-history/{exchange}/{symbol}", stub.setHistory)
	mux.HandleFunc("GET /candle-history/{exchange}/{symbol}", stub.historyRequests)
	mux.HandleFunc("DELETE /candle-history/{exchange}/{symbol}", stub.deleteHistory)
	for exchange, venue := range candleVenues {
		mux.HandleFunc("GET "+venue.path, func(w http.ResponseWriter, r *http.Request) {
			stub.listCandles(w, r, exchange, venue)
		})
	}
}

func (s *candleStub) setHistory(w http.ResponseWriter, r *http.Request) {
	market := candleMarket{exchange: r.PathValue("exchange"), symbol: r.PathValue("symbol")}
	if _, ok := candleVenues[market.exchange]; !ok {
		http.Error(w, "unknown candle exchange", http.StatusBadRequest)
		return
	}
	var history candleHistory
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&history); err != nil ||
		history.StartMS <= 0 || history.EndMS <= history.StartMS {
		http.Error(w, "expected a candle history with valid time bounds", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.fixtures[market] = &candleFixture{history: history}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *candleStub) historyRequests(w http.ResponseWriter, r *http.Request) {
	market := candleMarket{exchange: r.PathValue("exchange"), symbol: r.PathValue("symbol")}
	s.mu.Lock()
	fixture := s.fixtures[market]
	var requests []candleRequest
	if fixture != nil {
		requests = slices.Clone(fixture.requests)
	}
	s.mu.Unlock()
	if fixture == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, requests)
}

func (s *candleStub) deleteHistory(w http.ResponseWriter, r *http.Request) {
	market := candleMarket{exchange: r.PathValue("exchange"), symbol: r.PathValue("symbol")}
	s.mu.Lock()
	delete(s.fixtures, market)
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *candleStub) listCandles(w http.ResponseWriter, r *http.Request, exchange string, venue candleVenue) {
	query := r.URL.Query()
	market := candleMarket{exchange: exchange, symbol: query.Get(venue.symbolParam)}
	interval := query.Get(venue.intervalParam)
	step := venue.intervals[interval].Milliseconds()
	cursor, cursorErr := strconv.ParseInt(query.Get(venue.cursorParam), 10, 64)
	limit, limitErr := strconv.Atoi(query.Get("limit"))
	if market.symbol == "" || step == 0 || cursorErr != nil || cursor <= 0 || limitErr != nil || limit < 1 || limit > 300 ||
		(exchange == "bybit" && query.Get("category") != "spot") {
		http.Error(w, "invalid historical candle query", http.StatusBadRequest)
		return
	}
	before := cursor
	if venue.inclusiveCursor {
		before++
	}

	s.mu.Lock()
	fixture := s.fixtures[market]
	if fixture == nil {
		s.mu.Unlock()
		http.Error(w, "no candle history configured for this market", http.StatusNotFound)
		return
	}
	fixture.requests = append(fixture.requests, candleRequest{Interval: interval, BeforeMS: before, Limit: limit})
	history := fixture.history
	s.mu.Unlock()
	if history.Unavailable {
		http.Error(w, "candle history unavailable", http.StatusServiceUnavailable)
		return
	}

	// Exchanges return the latest limit candles before the cursor. Only emit
	// candles fully contained in the configured fixture.
	lastOpen := min(before-1, history.EndMS-step)
	rows := make([][]any, 0, limit)
	for open := lastOpen - lastOpen%step; open >= history.StartMS && len(rows) < limit; open -= step {
		var timestamp any = strconv.FormatInt(open, 10)
		if exchange == "binance" {
			timestamp = open
		}
		row := []any{timestamp, venue.prices[0], venue.prices[1], venue.prices[2], venue.prices[3]}
		if exchange == "okx" {
			row = append(row, "0", "0", "0", "1")
		}
		rows = append(rows, row)
	}

	switch exchange {
	case "binance":
		slices.Reverse(rows)
		writeJSON(w, rows)
	case "bybit":
		writeJSON(w, map[string]any{"retCode": 0, "result": map[string]any{"list": rows}})
	case "okx":
		writeJSON(w, map[string]any{"code": "0", "data": rows})
	}
}
