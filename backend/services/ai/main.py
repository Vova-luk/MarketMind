import logging
import os
from concurrent.futures import ThreadPoolExecutor
from contextlib import asynccontextmanager
from datetime import datetime, timedelta, timezone
from threading import Lock
from typing import Annotated, Literal

import grpc
from fastapi import FastAPI, HTTPException, Request
from google.protobuf.timestamp_pb2 import Timestamp
from pydantic import AwareDatetime, BaseModel, Field, model_validator

import forecast_pb2
import forecast_pb2_grpc
from forecast import load_pipeline, predict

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


class ForecastBusy(Exception):
    pass


class ForecastFailed(Exception):
    pass


def calculate_forecast(payload: ForecastRequest, state) -> ForecastResponse:
    if not state.inference_lock.acquire(blocking=False):
        raise ForecastBusy("forecast service is busy")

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
        raise ForecastFailed("forecast failed") from exc
    finally:
        state.inference_lock.release()

    return ForecastResponse(
        model=state.model_id,
        interval=payload.interval,
        last_candle_time=last_candle_time,
        points=points,
    )


class ForecastRPC(forecast_pb2_grpc.ForecastServiceServicer):
    def __init__(self, state):
        self.state = state

    def Predict(self, request, context):
        try:
            if not request.HasField("last_candle_time"):
                raise ValueError("last_candle_time is required")
            payload = ForecastRequest(
                prices=list(request.prices),
                last_candle_time=request.last_candle_time.ToDatetime(tzinfo=timezone.utc),
                interval=GRPC_INTERVALS.get(request.interval),
                horizon_steps=request.horizon_steps,
            )
        except (ValueError, OverflowError):
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, "invalid forecast request")

        try:
            result = calculate_forecast(payload, self.state)
        except ForecastBusy as exc:
            context.abort(grpc.StatusCode.RESOURCE_EXHAUSTED, str(exc))
        except ForecastFailed as exc:
            context.abort(grpc.StatusCode.INTERNAL, str(exc))

        response = forecast_pb2.PredictResponse(
            model=result.model,
            interval=request.interval,
        )
        response.last_candle_time.FromDatetime(result.last_candle_time)
        for item in result.points:
            timestamp = Timestamp()
            timestamp.FromDatetime(item.timestamp)
            response.points.add(timestamp=timestamp, p10=item.p10, p50=item.p50, p90=item.p90)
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


@app.post("/predict", response_model=ForecastResponse)
def forecast(payload: ForecastRequest, request: Request):
    try:
        return calculate_forecast(payload, request.app.state)
    except ForecastBusy as exc:
        raise HTTPException(status_code=429, detail=str(exc)) from exc
    except ForecastFailed as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
