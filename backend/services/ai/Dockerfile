FROM python:3.12-slim

WORKDIR /app

ENV PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    HF_HOME=/model-cache

COPY requirements.txt .
RUN pip install --no-cache-dir --index-url https://download.pytorch.org/whl/cpu torch \
    && pip install --no-cache-dir -r requirements.txt

COPY main.py forecast.py forecast_pb2.py forecast_pb2_grpc.py ./

EXPOSE 8000 50052

CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8000"]
