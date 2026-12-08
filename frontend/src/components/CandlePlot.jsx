import { useState } from 'react';
import { Minus, Plus } from 'lucide-react';

const WIDTH = 360;
const HEIGHT = 202;

const PLOT = {
  left: 4,
  right: 296,
  top: 10,
  bottom: 175,
};

const INTERVALS = {
  '5m': 5 * 60 * 1000,
  '1h': 60 * 60 * 1000,
  '4h': 4 * 60 * 60 * 1000,
};

const GREEN = '#16a34a';
const RED = '#ef4444';



function formatPrice(value) {
  return Number(value).toLocaleString('ru-RU', {
    maximumSignificantDigits: 8,
  });
}



function formatExactPrice(value) {
  const [integer, fraction] = String(value).split('.');

  const formattedInteger = integer.replace(
    /\B(?=(\d{3})+(?!\d))/g,
    ' '
  );

  return fraction === undefined
    ? formattedInteger
    : `${formattedInteger},${fraction}`;
}



function formatDate(timestamp) {
  return new Date(timestamp).toLocaleString('ru-RU', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

function formatTime(timestamp, range) {
  const date = new Date(timestamp);

  if (range === '1d') {
    return date.toLocaleTimeString('ru-RU', {
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  return date.toLocaleDateString('ru-RU', {
    day: '2-digit',
    month: '2-digit',
  });
}


export default function CandlePlot({
  page,
  range,
  quoteAsset,
}) {


  const [selectedTime, setSelectedTime] = useState(null);



  const candles = page.candles
    .map(candle => ({
      time: Number(candle.open_time_ms),
      open: Number(candle.open),
      high: Number(candle.high),
      low: Number(candle.low),
      close: Number(candle.close),

      raw: candle,
    }))
    .filter(candle =>
      [
        candle.time,
        candle.open,
        candle.high,
        candle.low,
        candle.close,
      ].every(Number.isFinite)
    );



  if (!candles.length) {
    return (
      <div className="h-56 flex items-center justify-center">
        <p className="text-sm text-gray-400">
          За этот период нет котировок
        </p>
      </div>
    );
  }



  const minPrice = Math.min(
    ...candles.map(candle => candle.low)
  );

  const maxPrice = Math.max(
    ...candles.map(candle => candle.high)
  );

  const padding =
    (maxPrice - minPrice) * 0.08 ||
    Math.max(Math.abs(maxPrice) * 0.001, 1e-12);

  const lowerPrice = minPrice - padding;
  const upperPrice = maxPrice + padding;

  const interval = INTERVALS[page.interval];


  const getX = time => {
    return PLOT.left +
      ((time - page.start_ms) / page.window_ms) *
      (PLOT.right - PLOT.left);
  };



  const getY = price => {
    return PLOT.top +
      ((upperPrice - price) / (upperPrice - lowerPrice)) *
      (PLOT.bottom - PLOT.top);
  };



  const getCandleX = candle => {
    return getX(candle.time + interval / 2);
  };



  const candleWidth = Math.max(
    0.65,
    Math.min(
      6,
      (PLOT.right - PLOT.left) *
      interval / page.window_ms * 0.75
    )
  );

  const selectedCandle =
    candles.find(candle => candle.time === selectedTime) ??
    candles[candles.length - 1];
  const selectedIndex = candles.indexOf(selectedCandle);


  const selectCandleByIndex = index => {
    const validIndex = Math.max(
        0,
        Math.min(candles.length - 1, index)
    );

    setSelectedTime(candles[validIndex].time);
  };


  const handlePointerDown = event => {
    const svg = event.currentTarget;

    const matrix = svg.getScreenCTM();

    if (!matrix) return;

    // Перевод координат экрана в координаты свг

    const point = new DOMPoint(
      event.clientX,
      event.clientY
    ).matrixTransform(matrix.inverse());

    if (
      point.x < PLOT.left ||
      point.x > PLOT.right ||
      point.y < PLOT.top ||
      point.y > PLOT.bottom
    ) {
      return;
    }


    // Ищем ближайшую к нажатию свечу

    const nearestCandle = candles.reduce(
      (nearest, current) => {

        const nearestDistance = Math.abs(
          getCandleX(nearest) - point.x
        );

        const currentDistance = Math.abs(
          getCandleX(current) - point.x
        );

        return currentDistance < nearestDistance
          ? current
          : nearest;
      }
    );

    setSelectedTime(nearestCandle.time);
  };


  // Выбор соседней свечи с клавиатуры

  const handleKeyDown = event => {
    if (
      event.key !== 'ArrowLeft' &&
      event.key !== 'ArrowRight'
    ) {
      return;
    }

    event.preventDefault();

    const currentIndex = candles.indexOf(selectedCandle);

    const nextIndex = Math.max(
      0,
      Math.min(
        candles.length - 1,
        currentIndex + (event.key === 'ArrowLeft' ? -1 : 1)
      )
    );

    setSelectedTime(candles[nextIndex].time);
  };


  // Данные выбранной свечи

  const candleInfo = [
    {
      label: 'Откр.',
      value: selectedCandle.raw.open,
    },
    {
      label: 'Макс.',
      value: selectedCandle.raw.high,
    },
    {
      label: 'Мин.',
      value: selectedCandle.raw.low,
    },
    {
      label: 'Закр.',
      value: selectedCandle.raw.close,
    },
  ];


  return (
    <div>

      {/* Дата и время выбранной свечи */}

      <div className="flex items-center justify-between
                      text-xs text-gray-500 mt-3 mb-2">

        <span>
          {formatDate(selectedCandle.time)}
        </span>

        <span>{quoteAsset}</span>

      </div>


      {/* Характеристики выбранной свечи */}

      <div
        className="grid grid-cols-2 gap-x-4 gap-y-3
                   text-xs text-gray-700
                   tabular-nums mb-4"
        aria-live="polite"
      >

        {candleInfo.map(item => (
          <div
            key={item.label}
            className="flex items-center
                       justify-between gap-2 min-w-0"
          >

            <span className="shrink-0">
              {item.label}
            </span>

            <span className="text-right break-all">
              {formatExactPrice(item.value)}
            </span>

          </div>
        ))}

      </div>


      {/* график */}

      <svg
        viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
        className="w-full block cursor-crosshair
                   focus-visible:outline-blue-500"
        style={{ touchAction: 'pan-y' }}
        onPointerDown={handlePointerDown}
        onKeyDown={handleKeyDown}
        tabIndex={0}
        role="img"
        aria-label="Свечной график. Нажмите на свечу для просмотра её данных."
      >

        {/* Горизонтальные линии и ось стоимости */}

        {Array.from({ length: 5 }, (_, index) => {

          const price =
            upperPrice -
            (upperPrice - lowerPrice) * index / 4;

          const y = getY(price);

          return (
            <g key={index}>

              <line
                x1={PLOT.left}
                x2={PLOT.right}
                y1={y}
                y2={y}
                stroke="#dfe3e9"
                strokeDasharray="3 3"
                strokeWidth="1"
              />

              <text
                x={WIDTH - 3}
                y={y + 3}
                textAnchor="end"
                fontSize="10"
                fill="#8e99ac"
              >
                {formatPrice(price)}
              </text>

            </g>
          );
        })}


        {/* Ось времени */}

        {[0, 0.25, 0.5, 0.75, 1].map(fraction => {

          const time =
            page.start_ms + page.window_ms * fraction;

          return (
            <text
              key={fraction}
              x={getX(time)}
              y={HEIGHT - 7}
              fontSize="10"
              fill="#8e99ac"
              textAnchor={
                fraction === 0
                  ? 'start'
                  : fraction === 1
                    ? 'end'
                    : 'middle'
              }
            >
              {formatTime(time, range)}
            </text>
          );
        })}


        {/* Подсветка выбранной свечи */}

        {selectedTime !== null && (
          <rect
            x={getCandleX(selectedCandle) - 3}
            y={PLOT.top}
            width={6}
            height={PLOT.bottom - PLOT.top}
            fill="#3b82f6"
            opacity="0.08"
            pointerEvents="none"
            />
        )}


        {/* свечи */}

        {candles.map(candle => {

          const x = getCandleX(candle);

          const color =
            candle.close >= candle.open
              ? GREEN
              : RED;

          const bodyTop = getY(
            Math.max(candle.open, candle.close)
          );

          const bodyHeight = Math.max(
            0.8,
            Math.abs(
              getY(candle.open) - getY(candle.close)
            )
          );

          return (
            <g key={candle.time}>

              {/* тень свечи */}

              <line
                x1={x}
                x2={x}
                y1={getY(candle.high)}
                y2={getY(candle.low)}
                stroke={color}
                strokeWidth="0.8"
              />


              {/* свеча */}

              <rect
                x={x - candleWidth / 2}
                y={bodyTop}
                width={candleWidth}
                height={bodyHeight}
                fill={color}
              />

            </g>
          );
        })}


        {/*линия выбранной свечи */}

        {selectedTime !== null && (
          <g pointerEvents="none">
            <line
                x1={getCandleX(selectedCandle)}
                x2={getCandleX(selectedCandle)}
                y1={PLOT.top}
                y2={PLOT.bottom}
                stroke="#64748b"
                strokeWidth="1"
                strokeDasharray="3 3"
            />

            <circle
                cx={getCandleX(selectedCandle)}
                cy={getY(selectedCandle.close)}
                r="2.5"
                fill="#3b82f6"
                stroke="white"
                strokeWidth="1"
            />
            </g>
        )}

      </svg>
        {/* Навигация по свечам */}

        <div className="mt-3 pt-3 border-t border-gray-100 space-y-2">

        {/* Заголовок и номер свечи */}

        <div className="flex items-center justify-between
                        text-xs text-gray-500">

            <span>Выбор свечи</span>

            <span className="tabular-nums">
            {selectedIndex + 1} / {candles.length}
            </span>

        </div>

        <div className="flex items-center gap-2">

            {/* Предыдущая свеча */}

            <button
            type="button"
            onClick={() =>
                selectCandleByIndex(selectedIndex - 1)
            }
            disabled={selectedIndex === 0}
            aria-label="Предыдущая свеча"
            className="w-8 h-8 shrink-0 rounded-lg
                        flex items-center justify-center
                        border border-gray-200 text-gray-500
                        cursor-pointer active:bg-gray-100
                        disabled:opacity-30
                        disabled:cursor-default"
            >
            <Minus className="w-4 h-4" />
            </button>


            {/* Ползунок выбора свечи */}

            <input
            type="range"
            min={0}
            max={candles.length - 1}
            step={1}
            value={selectedIndex}
            disabled={candles.length <= 1}
            onChange={event =>
                selectCandleByIndex(Number(event.target.value))
            }
            aria-label="Выбор свечи"
            aria-valuetext={
                `${selectedIndex + 1} из ${candles.length}, ` +
                formatDate(selectedCandle.time)
            }
            className="candle-slider flex-1 min-w-0"
            style={{
                '--progress': `${
                candles.length > 1
                    ? selectedIndex / (candles.length - 1) * 100
                    : 0
                }%`,
            }}
            />


            {/* Следующая свеча */}

            <button
            type="button"
            onClick={() =>
                selectCandleByIndex(selectedIndex + 1)
            }
            disabled={selectedIndex === candles.length - 1}
            aria-label="Следующая свеча"
            className="w-8 h-8 shrink-0 rounded-lg
                        flex items-center justify-center
                        border border-gray-200 text-gray-500
                        cursor-pointer active:bg-gray-100
                        disabled:opacity-30
                        disabled:cursor-default"
            >
            <Plus className="w-4 h-4" />
            </button>

        </div>


        {/* Подписи под ползунком */}

        <div className="flex items-center justify-between
                        text-[10px] text-gray-400">

            <span>Начало периода</span>

            <span>Конец периода</span>

        </div>

        </div>
    </div>
  );
}