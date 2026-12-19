import unittest
from unittest.mock import patch

import numpy as np
from fastapi.testclient import TestClient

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
        self.client = self.enterContext(TestClient(app))
        self.payload = {
            "prices": [98.5, 99.3, 100.2],
            "last_candle_time": "2026-12-19T12:00:00Z",
            "interval": "1h",
            "horizon_steps": 2,
        }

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

    def test_busy(self):
        with app.state.inference_lock:
            self.assertEqual(self.client.post("/predict", json=self.payload).status_code, 429)
        self.pipeline.predict_quantiles.assert_not_called()

    def test_inference_failure_releases_lock(self):
        self.pipeline.predict_quantiles.side_effect = RuntimeError("model error")
        with self.assertLogs("main", level="ERROR"):
            self.assertEqual(self.client.post("/predict", json=self.payload).status_code, 500)
        self.pipeline.predict_quantiles.side_effect = None
        self.assertEqual(self.client.post("/predict", json=self.payload).status_code, 200)


if __name__ == "__main__":
    unittest.main()
