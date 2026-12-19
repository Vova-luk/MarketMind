from math import isfinite

import numpy as np


def load_pipeline(model_id):
    from chronos import Chronos3Pipeline

    return Chronos3Pipeline.from_pretrained(model_id, device_map="cpu")


def predict(pipeline, prices, last_candle_time, step, horizon_steps):
    quantiles, _ = pipeline.predict_quantiles(
        [np.asarray(prices, dtype=np.float64)],
        prediction_length=horizon_steps,
        quantile_levels=[0.1, 0.5, 0.9],
        snap_integers=False,
    )
    values = quantiles[0][0].tolist()
    if len(values) != horizon_steps:
        raise ValueError("unexpected forecast length")

    points = []
    for index, (p10, p50, p90) in enumerate(values, start=1):
        if not all(isfinite(value) for value in (p10, p50, p90)) or not p10 <= p50 <= p90:
            raise ValueError("invalid forecast quantiles")
        points.append({
            "timestamp": last_candle_time + index * step,
            "p10": p10,
            "p50": p50,
            "p90": p90,
        })
    return points
