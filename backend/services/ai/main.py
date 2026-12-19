import logging
import os
from contextlib import asynccontextmanager
from datetime import datetime, timedelta, timezone
from threading import Lock
from typing import Annotated, Literal

from fastapi import FastAPI, HTTPException, Request
from pydantic import AwareDatetime, BaseModel, Field, model_validator

from forecast import load_pipeline, predict

logger = logging.getLogger(__name__)

INTERVALS = {
    "5m": timedelta(minutes=5),
    "1h": timedelta(hours=1),
    "4h": timedelta(hours=4),
    "1d": timedelta(days=1),
}

Price = Annotated[float, Field(gt=0, allow_inf_nan=False)]


class ForecastRequest(BaseModel):
    prices: list[Price] = Field(min_length=2, max_length=32768)
    last_candle_time: AwareDatetime
    interval: Literal["5m", "1h", "4h", "1d"]
    horizon_steps: int = Field(ge=1, le=288, strict=True)

    @model_validator(mode="after")
    def validate_horizon(self):
        try:
            self.last_candle_time.astimezone(timezone.utc) + self.horizon_steps * INTERVALS[self.interval]
        except OverflowError as exc:
            raise ValueError("forecast timestamps exceed supported datetime range") from exc
        return self


class ForecastPoint(BaseModel):
    timestamp: datetime
    p10: float
    p50: float
    p90: float


class ForecastResponse(BaseModel):
    model: str
    interval: str
    last_candle_time: datetime
    points: list[ForecastPoint]


@asynccontextmanager
async def lifespan(app: FastAPI):
    app.state.model_id = os.getenv("AI_MODEL_ID", "amazon/chronos-3-mini")
    app.state.pipeline = load_pipeline(app.state.model_id)
    app.state.inference_lock = Lock()
    yield


app = FastAPI(title="MarketMind AI Service", lifespan=lifespan)


@app.get("/health")
def health():
    return {"status": "ok"}


@app.post("/predict", response_model=ForecastResponse)
def forecast(payload: ForecastRequest, request: Request):
    state = request.app.state
    if not state.inference_lock.acquire(blocking=False):
        raise HTTPException(status_code=429, detail="forecast service is busy")

    last_candle_time = payload.last_candle_time.astimezone(timezone.utc)
    try:
        points = predict(
            state.pipeline,
            payload.prices,
            last_candle_time,
            INTERVALS[payload.interval],
            payload.horizon_steps,
        )
    except Exception as exc:
        logger.exception("Forecast failed")
        raise HTTPException(status_code=500, detail="forecast failed") from exc
    finally:
        state.inference_lock.release()

    return ForecastResponse(
        model=state.model_id,
        interval=payload.interval,
        last_candle_time=last_candle_time,
        points=points,
    )
