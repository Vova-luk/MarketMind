import { useMemo } from 'react';
import CandlePlot from './CandlePlot';

export default function ForecastChart({ result, period, quoteAsset }) {
  // История и прогноз идут подряд с одним шагом
  const page = useMemo(() => ({
    interval: period.interval,
    start_ms: result.candles[0].time,
    window_ms: result.candles.length * period.step,
    candles: result.candles.map(({ time, ...ohlc }) => ({
      open_time_ms: time,
      ...ohlc,
    })),
  }), [period, result]);

  return (
    <CandlePlot
      page={page}
      range={period.value}
      quoteAsset={quoteAsset}
      forecastStartMs={result.asOf}
    />
  );
}