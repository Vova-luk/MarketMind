import numpy as np


def load_pipeline(model_id):
    from chronos import Chronos3Pipeline

    return Chronos3Pipeline.from_pretrained(model_id, device_map="cpu")


def predict_candles(pipeline, candles, last_candle_time, step, horizon_steps):
    history = np.asarray(
        [[candle.open, candle.high, candle.low, candle.close] for candle in candles],
        dtype=np.float64,
    ).T
    quantiles, _ = pipeline.predict_quantiles(
        [np.log(history)],
        prediction_length=horizon_steps,
        quantile_levels=[0.5],
        clip_nonnegative=False,
        snap_integers=False,
    )
    values = np.asarray(quantiles[0].tolist(), dtype=np.float64)
    if values.shape != (4, horizon_steps, 1):
        raise ValueError("unexpected candle forecast shape")
    with np.errstate(over="ignore", under="ignore"):
        prices = np.exp(values[:, :, 0])
    if not np.all(np.isfinite(prices)) or np.any(prices <= 0):
        raise ValueError("invalid forecast prices")

    return [
        {
            "open_time": last_candle_time + index * step,
            "open": float(open_price),
            "high": float(max(high_price, open_price, close_price)),
            "low": float(min(low_price, open_price, close_price)),
            "close": float(close_price),
        }
        for index, (open_price, high_price, low_price, close_price) in enumerate(prices.T)
    ]
