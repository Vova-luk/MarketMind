# AI Service

Внутренний HTTP-сервис прогнозирования цен MarketMind. Использует
[Chronos-3 Mini](https://huggingface.co/amazon/chronos-3-mini) на CPU.
Модель загружается при старте приложения. Docker хранит скачанные веса
в именованном томе.

## Запуск

Из каталога `backend`:

```bash
docker compose --env-file .env -f deploy/compose.yaml --profile ai up --build -d ai
docker compose --env-file .env -f deploy/compose.yaml --profile ai logs -f ai
```

Адрес в сети Compose — `http://ai:8000`. Профиль `ai` включает сервис
в обычный стек по запросу и позволяет запускать существующие тестовые
контейнеры без скачивания модели. Для смены модели задайте
`AI_MODEL_ID` в `backend/.env`.

## HTTP-контракт

`GET /health` отвечает после загрузки модели.

`POST /predict` принимает цены закрытия последовательных свечей
от старой к новой, с равномерным шагом и без пропусков. `last_candle_time`
обозначает время последней свечи (в той же системе отсчёта, что и график).
Поддерживаются интервалы `5m`, `1h`, `4h`, `1d`, от 2 до 32768
исторических значений и от 1 до 288 прогнозных шагов.

Пример запроса:

```json
{
  "prices": [98.5, 99.3, 100.2],
  "last_candle_time": "2026-12-19T12:00:00Z",
  "interval": "1h",
  "horizon_steps": 2
}
```

В ответе возвращаются имя модели, интервал, время последней исходной свечи
в UTC и массив `points`. Каждая точка содержит `timestamp`, `p10`,
`p50` и `p90` — прогнозные квантили цены. P50 — медиана прогноза,
P10 и P90 — границы центрального 80%-го прогнозного диапазона модели
для отдельной точки. Фактическое покрытие нужно проверить на истории.

Проверить сервис внутри контейнера можно так:

```bash
docker compose --env-file .env -f deploy/compose.yaml exec -T ai python - <<'PYTHON'
import json
import urllib.request

payload = {
    "prices": [98.5, 99.3, 100.2],
    "last_candle_time": "2026-12-19T12:00:00Z",
    "interval": "1h",
    "horizon_steps": 2,
}
request = urllib.request.Request(
    "http://127.0.0.1:8000/predict",
    data=json.dumps(payload).encode(),
    headers={"Content-Type": "application/json"},
)
with urllib.request.urlopen(request) as response:
    print(response.read().decode())
PYTHON
```

Некорректный запрос возвращает HTTP 422, занятая модель — HTTP 429,
ошибка вычисления — HTTP 500.

## Тесты

В каталоге `backend/services/ai`:

```bash
python -m pip install -r requirements-test.txt
python -m unittest discover -s tests
```

Тесты HTTP-контракта используют заглушку модели. Для проверки реального
прогноза используйте запрос выше.
