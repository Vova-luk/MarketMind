package exchangedata

import (
	"context"

	marketservice "marketmind/api/internal/service/markets"
)

// CandlesStub stands in for the Exchange Data candles RPC.
type CandlesStub struct{}

func (CandlesStub) GetCandles(context.Context, string, string, marketservice.CandleWindow) (marketservice.CandlePage, error) {
	return marketservice.CandlePage{}, marketservice.ErrCandlesNotImplemented
}
