import logging
import os
from concurrent.futures import ThreadPoolExecutor
from contextlib import asynccontextmanager
from datetime import timedelta, timezone
from threading import Lock
from typing import Annotated, Literal

import grpc
from fastapi import FastAPI
from pydantic import AwareDatetime, BaseModel, Field, model_validator

import forecast_pb2
import forecast_pb2_grpc
from forecast import load_pipeline, predict_candles

logger = logging.getLogger(__name__)

INTERVALS = {
    "5m": timedelta(minutes=5),
    "1h": timedelta(hours=1),
    "4h": timedelta(hours=4),
    "1d": timedelta(days=1),
}

GRPC_INTERVALS = {
    forecast_pb2.CANDLE_INTERVAL_5_MINUTES: "5m",
    forecast_pb2.CANDLE_INTERVAL_1_HOUR: "1h",
    forecast_pb2.CANDLE_INTERVAL_4_HOURS: "4h",
    forecast_pb2.CANDLE_INTERVAL_1_DAY: "1d",
}

Price = Annotated[float, Field(gt=0, allow_inf_nan=False)]


class Candle(BaseModel):
    open_time: AwareDatetime
    open: Price
    high: Price
    low: Price
    close: Price

    @model_validator(mode="after")
    def validate_prices(self):
        if self.low > min(self.open, self.close) or self.high < max(self.open, self.close):
            raise ValueError("invalid OHLC prices")
        return self


class CandleForecastRequest(BaseModel):
    candles: list[Candle] = Field(min_length=2, max_length=32768)
    last_candle_time: AwareDatetime
    interval: Literal["5m", "1h", "4h", "1d"]
    horizon_steps: int = Field(ge=1, le=288, strict=True)

    @model_validator(mode="after")
    def validate_history(self):
        step = INTERVALS[self.interval]
        try:
            self.last_candle_time + self.horizon_steps * step
            for index, candle in enumerate(reversed(self.candles), start=1):
                if candle.open_time != self.last_candle_time - index * step:
                    raise ValueError("candle history must be consecutive")
        except OverflowError as exc:
            raise ValueError("forecast timestamps exceed supported datetime range") from exc
        return self


class ForecastBusy(Exception):
    pass


class ForecastFailed(Exception):
    pass


def run_inference(payload: CandleForecastRequest, state):
    if not state.inference_lock.acquire(blocking=False):
        raise ForecastBusy("forecast service is busy")

    last_candle_time = payload.last_candle_time.astimezone(timezone.utc)
    try:
        return predict_candles(
            state.pipeline,
            payload.candles,
            last_candle_time,
            INTERVALS[payload.interval],
            payload.horizon_steps,
        )
    except Exception as exc:
        logger.exception("Forecast failed")
        raise ForecastFailed("forecast failed") from exc
    finally:
        state.inference_lock.release()


class ForecastRPC(forecast_pb2_grpc.ForecastServiceServicer):
    def __init__(self, state):
        self.state = state

    def PredictCandles(self, request, context):
        try:
            if not request.HasField("last_candle_time") or any(
                not candle.HasField("open_time") for candle in request.candles
            ):
                raise ValueError("candle timestamps are required")
            payload = CandleForecastRequest(
                last_candle_time=request.last_candle_time.ToDatetime(tzinfo=timezone.utc),
                interval=GRPC_INTERVALS.get(request.interval),
                horizon_steps=request.horizon_steps,
                candles=[
                    Candle(
                        open_time=candle.open_time.ToDatetime(tzinfo=timezone.utc),
                        open=candle.open,
                        high=candle.high,
                        low=candle.low,
                        close=candle.close,
                    )
                    for candle in request.candles
                ],
            )
        except (ValueError, OverflowError):
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, "invalid candle forecast request")

        try:
            candles = run_inference(payload, self.state)
        except ForecastBusy as exc:
            context.abort(grpc.StatusCode.RESOURCE_EXHAUSTED, str(exc))
        except ForecastFailed as exc:
            context.abort(grpc.StatusCode.INTERNAL, str(exc))

        response = forecast_pb2.PredictCandlesResponse(
            model=self.state.model_id,
            interval=request.interval,
            last_candle_time=request.last_candle_time,
        )
        for item in candles:
            candle = response.candles.add(
                open=item["open"], high=item["high"], low=item["low"], close=item["close"]
            )
            candle.open_time.FromDatetime(item["open_time"])
        return response


@asynccontextmanager
async def lifespan(app: FastAPI):
    app.state.model_id = os.getenv("AI_MODEL_ID", "amazon/chronos-3-mini")
    app.state.pipeline = load_pipeline(app.state.model_id)
    app.state.inference_lock = Lock()
    with ThreadPoolExecutor(max_workers=8) as executor:
        server = grpc.server(executor, maximum_concurrent_rpcs=8)
        forecast_pb2_grpc.add_ForecastServiceServicer_to_server(ForecastRPC(app.state), server)
        app.state.grpc_port = server.add_insecure_port(os.getenv("AI_GRPC_ADDRESS", "0.0.0.0:50052"))
        server.start()
        try:
            yield
        finally:
            server.stop(grace=5).wait()


app = FastAPI(title="MarketMind AI Service", lifespan=lifespan)


@app.get("/health")
def health():
    return {"status": "ok"}
