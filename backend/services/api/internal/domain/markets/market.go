package markets

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type Key struct {
	ExchangeID int32
	ExternalID string
}

func (k Key) Valid() bool {
	return k.ExchangeID > 0 && ValidCode(k.ExternalID, 255)
}

func ValidCode(code string, maxLength int) bool {
	return code != "" && utf8.ValidString(code) && utf8.RuneCountInString(code) <= maxLength &&
		strings.IndexFunc(code, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF'
		}) == -1
}

type Instrument struct {
	ExternalID string
	BaseAsset  string
	QuoteAsset string
	Price      *string
}

type TrackedMarket struct {
	ExchangeName string
	MarketID     int64
	ExternalID   string
}
