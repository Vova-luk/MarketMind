import unittest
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
            [np.array([[[99, 101, 103], [100, 102, 104]]])],
            None,
        )
        self.enterContext(patch.dict("os.environ", {"AI_GRPC_ADDRESS": "127.0.0.1:0"}))
        self.client = self.enterContext(TestClient(app))
        channel = self.enterContext(grpc.insecure_channel(f"127.0.0.1:{app.state.grpc_port}"))
        self.rpc = forecast_pb2_grpc.ForecastServiceStub(channel)
        self.payload = {
            "prices": [98.5, 99.3, 100.2],
            "last_candle_time": "2026-12-19T12:00:00Z",
            "interval": "1h",
            "horizon_steps": 2,
        }
        self.grpc_payload = forecast_pb2.PredictRequest(
            prices=self.payload["prices"],
            interval=forecast_pb2.CANDLE_INTERVAL_1_HOUR,
            horizon_steps=2,
        )
        self.grpc_payload.last_candle_time.FromJsonString(self.payload["last_candle_time"])

    def test_health(self):
        self.assertEqual(self.client.get("/health").json(), {"status": "ok"})

    def test_forecast(self):
        response = self.client.post("/predict", json=self.payload)
        self.assertEqual(response.status_code, 200, response.text)
        self.assertEqual(response.json()["points"], [
            {"timestamp": "2026-12-19T13:00:00Z", "p10": 99, "p50": 101, "p90": 103},
            {"timestamp": "2026-12-19T14:00:00Z", "p10": 100, "p50": 102, "p90": 104},
        ])
        args, kwargs = self.pipeline.predict_quantiles.call_args
        np.testing.assert_array_equal(args[0][0], self.payload["prices"])
        self.assertEqual(kwargs["prediction_length"], 2)
        self.assertEqual(kwargs["quantile_levels"], [0.1, 0.5, 0.9])

    def test_invalid_input(self):
        for changes in (
            {"prices": []}, {"prices": [-1, 100]}, {"prices": ["NaN", 100]},
            {"interval": "7d"}, {"horizon_steps": 0}, {"horizon_steps": 289},
            {"last_candle_time": "2026-12-19T12:00:00"},
        ):
            with self.subTest(changes=changes):
                response = self.client.post("/predict", json=self.payload | changes)
                self.assertEqual(response.status_code, 422)
        self.pipeline.predict_quantiles.assert_not_called()

    def test_grpc_forecast_horizons(self):
        for interval, steps, expected_last_time in (
            (forecast_pb2.CANDLE_INTERVAL_1_HOUR, 24, "2026-12-20T00:00:00Z"),
            (forecast_pb2.CANDLE_INTERVAL_4_HOURS, 42, "2026-12-26T00:00:00Z"),
            (forecast_pb2.CANDLE_INTERVAL_1_DAY, 30, "2027-01-18T00:00:00Z"),
        ):
            with self.subTest(interval=interval):
                self.pipeline.predict_quantiles.return_value = (
                    [np.tile([99, 101, 103], (1, steps, 1))],
                    None,
                )
                request = forecast_pb2.PredictRequest(
                    prices=[100.0] * 300,
                    interval=interval,
                    horizon_steps=steps,
                )
                request.last_candle_time.FromJsonString("2026-12-19T00:00:00Z")
                response = self.rpc.Predict(request, timeout=2)
                self.assertEqual(response.interval, interval)
                self.assertEqual(response.last_candle_time, request.last_candle_time)
                self.assertEqual(response.model, app.state.model_id)
                self.assertEqual(len(response.points), steps)
                self.assertEqual(response.points[-1].timestamp.ToJsonString(), expected_last_time)
                self.assertEqual((response.points[0].p10, response.points[0].p50, response.points[0].p90), (99, 101, 103))
                self.assertEqual(self.pipeline.predict_quantiles.call_args.kwargs["prediction_length"], steps)

    def test_grpc_invalid_input(self):
        requests = [
            forecast_pb2.PredictRequest(),
            forecast_pb2.PredictRequest(prices=[100, 101], interval=forecast_pb2.CANDLE_INTERVAL_1_HOUR, horizon_steps=2),
        ]
        for prices, interval, steps in (
            ([], forecast_pb2.CANDLE_INTERVAL_1_HOUR, 2),
            ([-1, 100], forecast_pb2.CANDLE_INTERVAL_1_HOUR, 2),
            ([float("nan"), 100], forecast_pb2.CANDLE_INTERVAL_1_HOUR, 2),
            ([100, 101], forecast_pb2.CANDLE_INTERVAL_UNSPECIFIED, 2),
            ([100, 101], forecast_pb2.CANDLE_INTERVAL_1_HOUR, 0),
            ([100, 101], forecast_pb2.CANDLE_INTERVAL_1_HOUR, 289),
        ):
            requests.append(forecast_pb2.PredictRequest(
                prices=prices,
                interval=interval,
                horizon_steps=steps,
                last_candle_time=self.grpc_payload.last_candle_time,
            ))
        for request in requests:
            with self.subTest(request=request):
                with self.assertRaises(grpc.RpcError) as error:
                    self.rpc.Predict(request, timeout=2)
                self.assertEqual(error.exception.code(), grpc.StatusCode.INVALID_ARGUMENT)
        self.pipeline.predict_quantiles.assert_not_called()

    def test_busy(self):
        with app.state.inference_lock:
            self.assertEqual(self.client.post("/predict", json=self.payload).status_code, 429)
            with self.assertRaises(grpc.RpcError) as error:
                self.rpc.Predict(self.grpc_payload, timeout=2)
            self.assertEqual(error.exception.code(), grpc.StatusCode.RESOURCE_EXHAUSTED)
        self.pipeline.predict_quantiles.assert_not_called()

    def test_inference_failure_releases_lock(self):
        self.pipeline.predict_quantiles.side_effect = RuntimeError("model error")
        with self.assertLogs("main", level="ERROR"):
            self.assertEqual(self.client.post("/predict", json=self.payload).status_code, 500)
            with self.assertRaises(grpc.RpcError) as error:
                self.rpc.Predict(self.grpc_payload, timeout=2)
            self.assertEqual(error.exception.code(), grpc.StatusCode.INTERNAL)
        self.pipeline.predict_quantiles.side_effect = None
        self.assertEqual(self.client.post("/predict", json=self.payload).status_code, 200)


if __name__ == "__main__":
    unittest.main()
