export const HORIZONS = [
  { value: '1d', label: '24 ч', interval: '1h', step: 3600000, count: 24, unit: '1 ч' },
  { value: '7d', label: '7 дней', interval: '4h', step: 14400000, count: 42, unit: '4 ч' },
  { value: '30d', label: '30 дней', interval: '1d', step: 86400000, count: 30, unit: '1 день' },
];

export function formatPrice(value, extraDigits = 0) {
  const digits = Math.max(2, 3 - Math.floor(Math.log10(Math.abs(value) || 1)));
  return value.toLocaleString('ru-RU', {
    maximumFractionDigits: Math.min(16, digits + extraDigits),
  });
}

export function formatTime(ms) {
  return new Date(ms).toLocaleString('ru-RU', {
    day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit',
  });
}

function parseCandle(candle, time) {
  const { open_time_ms, open, high, low, close } = candle;
  const prices = [open, high, low, close].map(Number);
  const [o, h, l, c] = prices;
  if (open_time_ms !== time ||
      !prices.every(price => Number.isFinite(price) && price > 0) ||
      l > Math.min(o, c) || h < Math.max(o, c)) {
    throw new Error('Invalid OHLC');
  }
  return { time, open: o, high: h, low: l, close: c };
}

export function readForecast(data, period, quoteAsset) {
  const asOf = Date.parse(data.as_of);
  const { count, step } = period;
  if (data.horizon !== period.value || data.interval !== period.interval ||
      data.quote_asset !== quoteAsset || !Number.isFinite(asOf) ||
      !Array.isArray(data.history) || !Array.isArray(data.forecast) ||
      data.history.length !== count || data.forecast.length !== count) {
    throw new Error('Invalid forecast');
  }
  const candles = [...data.history, ...data.forecast].map(
    (item, i) => parseCandle(item, asOf + (i - count) * step)
  );
  const baseline = candles[count - 1].close;
  const close = candles.at(-1).close;
  const percent = (close / baseline - 1) * 100;
  const model = data.model === 'amazon/chronos-3-mini' ? 'Chronos-3 Mini' : data.model;
  return { asOf, candles, baseline, close, percent, model, end: asOf + step * count };
}

export function forecastError(error) {
  const status = error.response?.status;
  const code = error.response?.data?.error?.code;
  if (status === 422) return 'Недостаточно истории без пропусков. Попробуйте другой период.';
  if (status === 429) return 'Модель занята. Повторите запрос через несколько секунд.';
  if (status === 504 || error.code === 'ECONNABORTED') return 'Расчёт занял слишком много времени. Попробуйте ещё раз.';
  if (status === 401 || status === 403) return 'Откройте приложение заново через Telegram.';
  if (status === 404) return 'Подписка или биржа больше недоступна.';
  if (code === 'MARKET_CANDLES_UNAVAILABLE' || status === 501) return 'История цен на этой бирже сейчас недоступна.';
  if (status === 503) return 'Сервис прогнозов временно недоступен. Попробуйте позже.';
  return 'Не удалось получить прогноз. Повторите запрос.';
}