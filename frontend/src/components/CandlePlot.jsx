import { useState, useId } from 'react';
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

const SELECTED_SCALE = 2.1;

function formatPrice(value) {
  return Number(value).toLocaleString('ru-RU', {
    maximumSignificantDigits: 8,
  });
}



function formatCandlePrice(value) {
  return Number(value).toLocaleString('ru-RU', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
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
  const clipId = useId();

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

  // Определяем выбранную свечу

  const selectedCandle =
    candles.find(candle => candle.time === selectedTime) ??
    candles[candles.length - 1];

  const selectedIndex = candles.indexOf(selectedCandle);


  // Ширина области графика

  const plotWidth = PLOT.right - PLOT.left;


  // Дополнительное пространство для выбранной свечи

  const extraDuration =
    interval * (SELECTED_SCALE - 1);


  // Условная длительность расширенного графика

  const expandedWindow =
    page.window_ms + extraDuration;


  // Ширина временного интервала обычной свечи

  const slotWidth =
    plotWidth * interval / expandedWindow;


  // Ширина обычной свечи

  const candleWidth = Math.min(
    6,
    slotWidth * 0.72
  );


  // Ширина выбранной свечи

  const selectedWidth = Math.min(
    18,
    slotWidth * SELECTED_SCALE * 0.72
  );


  // Новая функция расчёта координаты X

  const getX = time => {
    const elapsed = time - page.start_ms;

    const selectedElapsed = Math.max(
      0,
      Math.min(
        interval,
        time - selectedCandle.time
      )
    );

    const expandedElapsed =
      elapsed +
      selectedElapsed * (SELECTED_SCALE - 1);

    return PLOT.left +
      expandedElapsed / expandedWindow * plotWidth;
  };


  const getY = price => {
    return PLOT.top +
      ((upperPrice - price) / (upperPrice - lowerPrice)) *
      (PLOT.bottom - PLOT.top);
  };


  // Определяем центр свечи

  const getCandleX = candle => {
    return getX(candle.time + interval / 2);
  };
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

    const point = new DOMPoint(
      event.clientX,
      event.clientY
    ).matrixTransform(matrix.inverse());


    // Проверяем границы графика

    if (
      point.x < PLOT.left ||
      point.x > PLOT.right ||
      point.y < PLOT.top ||
      point.y > PLOT.bottom
    ) {
      return;
    }


    // Ищем свечу по её временному интервалу

    const clickedCandle = candles.find(candle => {
      const left = getX(candle.time);

      const right = getX(
        candle.time + interval
      );

      return point.x >= left && point.x < right;
    });


    // Если попали в интервал свечи

    if (clickedCandle) {
      setSelectedTime(clickedCandle.time);
      return;
    }


    // Если нажали на пустой участок графика,
    // выбираем ближайшую свечу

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

  const isGrowing =selectedCandle.close >= selectedCandle.open;

  const candleColor = isGrowing
    ? 'text-green-600'
    : 'text-red-500';

  const candleChange = selectedCandle.open > 0
    ? (
        (selectedCandle.close - selectedCandle.open) /
        selectedCandle.open
      ) * 100
    : null;

  const formattedChange = candleChange === null
    ? '—'
    : `${candleChange > 0 ? '+' : ''}${formatCandlePrice(candleChange)}%`;


  return (
    <div>

      {/* Информация о выбранной свече */}

      <div className="candle-info mt-2 mb-1 rounded-lg
                      bg-gray-50 px-2.5 py-2">

        {/* Дата, время и изменение стоимости */}

        <div className="flex items-center justify-between
                        gap-2 mb-2 text-[10px]
                        leading-tight text-gray-500">

          <span>
            {formatDate(selectedCandle.time)}
            {' · '}
            {quoteAsset}
          </span>

          <span
            className={`font-medium tabular-nums
                        shrink-0 ${candleColor}`}
          >
            {formattedChange}
          </span>

        </div>


        {/* Характеристики свечи */}

        <div
          className="candle-info-grid grid grid-cols-2
                    gap-y-2 tabular-nums"
          aria-live="polite"
        >

          {candleInfo.map((item, index) => (
            <div
              key={item.label}
              className="candle-info-item flex flex-col
                        items-center gap-1 min-w-0 px-1"
            >

              {/* Название характеристики */}

              <span className="text-[10px] leading-none
                              text-gray-400">
                {item.label}
              </span>


              {/* Значение характеристики */}

              <span
                className={`text-[11px] leading-tight
                            font-semibold text-center
                            break-all ${
                  index === 3
                    ? candleColor
                    : 'text-gray-800'
                }`}
              >
                {formatCandlePrice(item.value)}
              </span>

            </div>
          ))}

        </div>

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
        <defs>
          <clipPath id={clipId}>
            <rect
              x={PLOT.left}
              y={PLOT.top}
              width={PLOT.right - PLOT.left}
              height={PLOT.bottom - PLOT.top}
            />
          </clipPath>
        </defs>

        {/* Подсветка выбранной свечи */}

        <g
          pointerEvents="none"
          clipPath={`url(#${clipId})`}
        >
          <rect
            x={getX(selectedCandle.time)}
            y={PLOT.top}
            width={slotWidth * SELECTED_SCALE}
            height={PLOT.bottom - PLOT.top}
            fill="#3b82f6"
            opacity="0.08"
          />

          <line
            x1={getCandleX(selectedCandle)}
            x2={getCandleX(selectedCandle)}
            y1={PLOT.top}
            y2={PLOT.bottom}
            stroke="#94a3b8"
            strokeWidth="1"
            strokeDasharray="3 3"
          />
        </g>


        {/* свечи */}

        <g clipPath={`url(#${clipId})`}>

        {candles.map(candle => {

          const x = getCandleX(candle);

          const isSelected =
            candle.time === selectedCandle.time;

          const width = isSelected
            ? selectedWidth
            : candleWidth;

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

              {/* Тень свечи */}

              <line
                x1={x}
                x2={x}
                y1={getY(candle.high)}
                y2={getY(candle.low)}
                stroke={color}
                strokeWidth={
                  Math.min(
                    isSelected ? 1.4 : 0.8,
                    width
                  )
                }
              />

              {/* Тело свечи */}

              <rect
                x={x - width / 2}
                y={bodyTop}
                width={width}
                height={bodyHeight}
                fill={color}
              />

            </g>
          );
        })}

      </g>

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