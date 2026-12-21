import unittest
from datetime import datetime, timedelta, timezone
from unittest.mock import patch

import grpc
import numpy as np
from fastapi.testclient import TestClient

import forecast_pb2
import forecast_pb2_grpc
from main import app


class ForecastAPITest(unittest.TestCase):
    def setUp(self):
        model_patch = patch("main.load_pipeline")
        model = model_patch.start()
        self.addCleanup(model_patch.stop)
        self.pipeline = model.return_value
        self.pipeline.predict_quantiles.return_value = (
            [np.log(np.tile(np.array([100, 110, 90, 103])[:, None, None], (1, 2, 1)))],
            None,
        )
        self.enterContext(patch.dict("os.environ", {"AI_GRPC_ADDRESS": "127.0.0.1:0"}))
        self.client = self.enterContext(TestClient(app))
        channel = self.enterContext(grpc.insecure_channel(f"127.0.0.1:{app.state.grpc_port}"))
        self.rpc = forecast_pb2_grpc.ForecastServiceStub(channel)
        self.grpc_payload = forecast_pb2.PredictCandlesRequest(
            interval=forecast_pb2.CANDLE_INTERVAL_1_HOUR,
            horizon_steps=2,
        )
        cutoff = datetime(2026, 12, 19, tzinfo=timezone.utc)
        self.grpc_payload.last_candle_time.FromDatetime(cutoff)
        for offset in (2, 1):
            candle = self.grpc_payload.candles.add(open=100, high=110, low=90, close=103)
            candle.open_time.FromDatetime(cutoff - timedelta(hours=offset))

    def test_health(self):
        self.assertEqual(self.client.get("/health").json(), {"status": "ok"})

    def test_only_candle_forecast(self):
        service = forecast_pb2.DESCRIPTOR.services_by_name["ForecastService"]
        self.assertEqual([method.name for method in service.methods], ["PredictCandles"])
        self.assertEqual(self.client.post("/predict").status_code, 404)

    def test_grpc_invalid_input(self):
        requests = [forecast_pb2.PredictCandlesRequest()]
        for field in ("last_candle_time", "candles", "interval", "horizon_steps"):
            request = forecast_pb2.PredictCandlesRequest()
            request.CopyFrom(self.grpc_payload)
            request.ClearField(field)
            requests.append(request)
        request = forecast_pb2.PredictCandlesRequest()
        request.CopyFrom(self.grpc_payload)
        request.horizon_steps = 289
        requests.append(request)
        for value in (-1, float("nan")):
            request = forecast_pb2.PredictCandlesRequest()
            request.CopyFrom(self.grpc_payload)
            request.candles[0].close = value
            requests.append(request)
        for request in requests:
            with self.subTest(request=request):
                with self.assertRaises(grpc.RpcError) as error:
                    self.rpc.PredictCandles(request, timeout=2)
                self.assertEqual(error.exception.code(), grpc.StatusCode.INVALID_ARGUMENT)
        self.pipeline.predict_quantiles.assert_not_called()

    def test_grpc_candle_forecast(self):
        cutoff = datetime(2026, 12, 19, tzinfo=timezone.utc)
        for interval, step, steps in (
            (forecast_pb2.CANDLE_INTERVAL_1_HOUR, timedelta(hours=1), 24),
            (forecast_pb2.CANDLE_INTERVAL_4_HOURS, timedelta(hours=4), 42),
            (forecast_pb2.CANDLE_INTERVAL_1_DAY, timedelta(days=1), 30),
        ):
            with self.subTest(interval=interval):
                medians = np.tile(np.array([100, 110, 90, 103])[:, None, None], (1, steps, 1))
                medians[:, -1, 0] = [100, 99, 104, 103]
                self.pipeline.predict_quantiles.return_value = ([np.log(medians)], None)
                request = forecast_pb2.PredictCandlesRequest(interval=interval, horizon_steps=steps)
                request.last_candle_time.FromDatetime(cutoff)
                for index in range(300):
                    candle = request.candles.add(open=100, high=110, low=90, close=103)
                    candle.open_time.FromDatetime(cutoff - (300 - index) * step)
                response = self.rpc.PredictCandles(request, timeout=2)
                self.assertEqual(len(response.candles), steps)
                self.assertEqual(response.interval, interval)
                self.assertEqual(response.last_candle_time, request.last_candle_time)
                self.assertEqual(response.model, app.state.model_id)
                for index, candle in enumerate(response.candles):
                    self.assertEqual(candle.open_time.ToDatetime(timezone.utc), cutoff + index * step)
                    expected = [100, 110, 90, 103] if index < steps - 1 else [100, 103, 100, 103]
                    np.testing.assert_allclose([candle.open, candle.high, candle.low, candle.close], expected)
                args, kwargs = self.pipeline.predict_quantiles.call_args
                np.testing.assert_allclose(args[0][0], np.log(np.tile([[100], [110], [90], [103]], (1, 300))))
                self.assertEqual(kwargs["prediction_length"], steps)
                self.assertEqual(kwargs["quantile_levels"], [0.5])

    def test_grpc_candle_forecast_rejects_invalid_history(self):
        cutoff = datetime(2026, 12, 19, tzinfo=timezone.utc)
        for high, hours in ((90, 2), (110, 3)):
            request = forecast_pb2.PredictCandlesRequest(
                interval=forecast_pb2.CANDLE_INTERVAL_1_HOUR, horizon_steps=2,
            )
            request.last_candle_time.FromDatetime(cutoff)
            for offset in (hours, 1):
                candle = request.candles.add(open=100, high=high, low=90, close=103)
                candle.open_time.FromDatetime(cutoff - timedelta(hours=offset))
            with self.subTest(request=request):
                with self.assertRaises(grpc.RpcError) as error:
                    self.rpc.PredictCandles(request, timeout=2)
                self.assertEqual(error.exception.code(), grpc.StatusCode.INVALID_ARGUMENT)
        self.pipeline.predict_quantiles.assert_not_called()

    def test_busy(self):
        with app.state.inference_lock:
            with self.assertRaises(grpc.RpcError) as error:
                self.rpc.PredictCandles(self.grpc_payload, timeout=2)
            self.assertEqual(error.exception.code(), grpc.StatusCode.RESOURCE_EXHAUSTED)
        self.pipeline.predict_quantiles.assert_not_called()

    def test_inference_failure_releases_lock(self):
        self.pipeline.predict_quantiles.side_effect = RuntimeError("model error")
        with self.assertLogs("main", level="ERROR"):
            with self.assertRaises(grpc.RpcError) as error:
                self.rpc.PredictCandles(self.grpc_payload, timeout=2)
            self.assertEqual(error.exception.code(), grpc.StatusCode.INTERNAL)
        self.pipeline.predict_quantiles.side_effect = None
        self.assertEqual(len(self.rpc.PredictCandles(self.grpc_payload, timeout=2).candles), 2)


if __name__ == "__main__":
    unittest.main()
