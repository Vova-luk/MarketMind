import { useState, useId, useRef, useEffect, useCallback } from 'react';
import { Minus, Plus } from 'lucide-react';
import { triggerHaptic } from '../utils/telegram';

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
  '1d': 24 * 60 * 60 * 1000,
};

const GREEN = '#16a34a';
const RED = '#ef4444';

const CANDLE_SCALES = [3, 2.5, 2, 1.5];

const HAPTIC_DELAY = 40;

function formatPrice(value) {
  return Number(value).toLocaleString('ru-RU', {
    maximumSignificantDigits: 8,
  });
}



function formatCandlePrice(value, isPercent = false) {
  const magnitude = Math.abs(Number(value));
  if (!isPercent && magnitude > 0 && magnitude < 1) {
    return magnitude < 1e-12
      ? Number(value).toExponential(3)
      : Number(value).toLocaleString('ru-RU', {
          minimumFractionDigits: 2,
          maximumFractionDigits: 3 - Math.floor(Math.log10(magnitude)),
        });
  }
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
    forecastStartMs = null,
  }) {


  const [selectedTime, setSelectedTime] = useState(null);
  const clipId = useId();

  const activePointerRef = useRef(null);
  const lastCandleRef = useRef(null);
  const lastHapticRef = useRef(-Infinity);

  const timerRef = useRef(null);

  const stopRepeat = useCallback(() => {
    clearTimeout(timerRef.current);

    timerRef.current = null;
  }, []);

  useEffect(() => {
    window.addEventListener('blur', stopRepeat);

    document.addEventListener(
      'visibilitychange',
      stopRepeat
    );

    return () => {
      stopRepeat();

      window.removeEventListener('blur', stopRepeat);

      document.removeEventListener(
        'visibilitychange',
        stopRepeat
      );
    };
  }, [page, stopRepeat]);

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


  const getCandleScale = index => {
    const distance = Math.abs(index - selectedIndex);

    return CANDLE_SCALES[distance] ?? 1;
  };


  // Определяем увеличенные свечи

  const expandedCandles = [];

  const radius = CANDLE_SCALES.length - 1;

  const firstIndex = Math.max(
    0,
    selectedIndex - radius
  );

  const lastIndex = Math.min(
    candles.length - 1,
    selectedIndex + radius
  );

  for (let i = firstIndex; i <= lastIndex; i++) {
    expandedCandles.push({
      time: candles[i].time,
      scale: getCandleScale(i),
    });
  }

  const extraDuration = expandedCandles.reduce(
    (sum, candle) =>
      sum + interval * (candle.scale - 1),
    0
  );


  // Условная длительность расширенного графика

  const expandedWindow =
    page.window_ms + extraDuration;


  // Ширина интервала обычной свечи

  const slotWidth =
    plotWidth * interval / expandedWindow;


  // Ширина тела обычной свечи

  const candleWidth = Math.min(
    6,
    slotWidth * 0.72
  );


  // Расчёт координаты X с учётом
  // всех увеличенных свечей

  const getX = time => {
    let elapsed = time - page.start_ms;

    for (const candle of expandedCandles) {
      const passed = Math.max(
        0,
        Math.min(
          interval,
          time - candle.time
        )
      );

      elapsed += passed * (candle.scale - 1);
    }

    return PLOT.left +
      elapsed / expandedWindow * plotWidth;
  };

  const hasForecast = Number.isFinite(forecastStartMs);
  const splitX = hasForecast ? getX(forecastStartMs) : null;
  const candleSource = hasForecast
    ? (selectedCandle.time >= forecastStartMs ? 'ИИ-прогноз' : 'История')
    : null;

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


  const getStepProps = direction => ({

    style: {
      touchAction: 'none',
      userSelect: 'none',
      WebkitTouchCallout: 'none',
    },

    onPointerDown(event) {
      if (!event.isPrimary || event.button !== 0) {
        return;
      }

      stopRepeat();

      event.currentTarget.setPointerCapture(
        event.pointerId
      );

      let index = selectedIndex;

      const edge = direction < 0
        ? 0
        : candles.length - 1;
      const step = (delay = 80) => {
        if (index === edge) {
          return;
        }

        index += direction;

        selectCandleByIndex(index);
        if (event.pointerType === 'touch') {
          vibrate();
        }
        if (index !== edge) {
          timerRef.current = setTimeout(
            step,
            delay
          );
        }
      };

      step(350);
    },


    onPointerUp: stopRepeat,
    onPointerCancel: stopRepeat,
    onLostPointerCapture: stopRepeat,
    onContextMenu: event => event.preventDefault(),

    onClick(event) {
      if (event.detail === 0) {
        selectCandleByIndex(
          selectedIndex + direction
        );
      }
    },

  });

const getPointerPosition = event => {
  const svg = event.currentTarget;

  const matrix = svg.getScreenCTM();

  if (!matrix) return null;

  return new DOMPoint(
    event.clientX,
    event.clientY
  ).matrixTransform(matrix.inverse());
};


// Поиск свечи по координате X

const findCandleByX = x => {
  const clickedCandle = candles.find(candle => {
    const left = getX(candle.time);

    const right = getX(
      candle.time + interval
    );

    return x >= left && x < right;
  });

  if (clickedCandle) {
    return clickedCandle;
  }

  // Если попали в пустой участок,
  // выбираем ближайшую свечу

  return candles.reduce((nearest, current) => {
    const nearestDistance = Math.abs(
      getCandleX(nearest) - x
    );

    const currentDistance = Math.abs(
      getCandleX(current) - x
    );

    return currentDistance < nearestDistance
      ? current
      : nearest;
  });
};


// Вибрационный отклик

const vibrate = () => {
  const now = performance.now();

  if (now - lastHapticRef.current < HAPTIC_DELAY) {
    return;
  }

  lastHapticRef.current = now;

  triggerHaptic('light');
};


// Начало касания графика

const handlePointerDown = event => {
    if (
      !event.isPrimary ||
      event.button !== 0 ||
      activePointerRef.current !== null
    ) {
      return;
    }

    const point = getPointerPosition(event);

    if (!point) return;

    // Проверяем границы графика

    if (
      point.x < PLOT.left ||
      point.x > PLOT.right ||
      point.y < PLOT.top ||
      point.y > PLOT.bottom
    ) {
      return;
    }

    activePointerRef.current = event.pointerId;

    event.currentTarget.setPointerCapture(
      event.pointerId
    );

    const candle = findCandleByX(point.x);

    lastCandleRef.current = candle.time;

    setSelectedTime(candle.time);
  };


  // Движение пальцем или зажатой мышью

  const handlePointerMove = event => {
    if (activePointerRef.current !== event.pointerId) {
      return;
    }

    const point = getPointerPosition(event);

    if (!point) return;

    // Ограничиваем движение границами графика

    const x = Math.max(
      PLOT.left,
      Math.min(PLOT.right, point.x)
    );

    const candle = findCandleByX(x);

    // Если свеча не изменилась,
    // повторно ничего не делаем

    if (lastCandleRef.current === candle.time) {
      return;
    }

    lastCandleRef.current = candle.time;

    setSelectedTime(candle.time);

    // Вибрация только при движении пальцем

    if (event.pointerType === 'touch') {
      vibrate();
    }
  };


  // Завершение касания графика

  const handlePointerEnd = event => {
    if (activePointerRef.current !== event.pointerId) {
      return;
    }

    activePointerRef.current = null;

    lastCandleRef.current = null;

    if (
      event.currentTarget.hasPointerCapture(
        event.pointerId
      )
    ) {
      event.currentTarget.releasePointerCapture(
        event.pointerId
      );
    }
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
      : candleChange !== 0 && Math.abs(candleChange) < 0.005
        ? (candleChange > 0 ? '< +0,01%' : '> −0,01%')
        : `${candleChange > 0 ? '+' : ''}${formatCandlePrice(candleChange, true)}%`;


  return (
    <div>

      {/* Информация о выбранной свече */}

      <div className="candle-info mt-2 mb-1 rounded-lg
                      bg-gray-50 px-2.5 py-2">
                        
                {hasForecast && (
                  <div className="mb-1.5 flex flex-wrap items-center justify-between gap-1 text-[11px]">
                    <span className="font-medium text-gray-600">Выбранная свеча</span>
                    <span className={selectedCandle.time >= forecastStartMs
                      ? 'font-medium text-blue-600' : 'font-medium text-gray-600'}>
                      {candleSource}
                    </span>
                  </div>
                )}
        {/* Дата, время и изменение стоимости */}

        <div className="flex items-center justify-between
                        gap-2 mb-2 text-[10px]
                        leading-tight text-gray-500">

          <span>
            {formatDate(selectedCandle.time)}
            {' '}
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
                  select-none focus-visible:outline-blue-500"
        style={{
          touchAction: 'pan-y',
          userSelect: 'none',
          WebkitUserSelect: 'none',
          WebkitTapHighlightColor: 'transparent',
        }}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        onPointerCancel={handlePointerEnd}
        onLostPointerCapture={handlePointerEnd}
        onKeyDown={handleKeyDown}
        tabIndex={0}
        role="img"
        aria-label="Свечной график. Проведите пальцем по графику для выбора свечи."
      >
        {hasForecast && (
          <rect x={splitX} y={PLOT.top} width={PLOT.right - splitX}
            height={PLOT.bottom - PLOT.top} fill="#eff5ff" />
        )}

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

        {hasForecast ? (
          <g textAnchor="middle" fontSize="12" fontWeight="500">
            <line x1={splitX} x2={splitX} y1={PLOT.top} y2={PLOT.bottom}
              stroke="#8696ac" strokeDasharray="4 4" />
            <text x={(PLOT.left + splitX) / 2} y={HEIGHT - 7} fill="#64748b">История</text>
            <text x={(splitX + PLOT.right) / 2} y={HEIGHT - 7} fill="#2563eb">ИИ-прогноз</text>
          </g>
        ) : [0, 0.25, 0.5, 0.75, 1].map(fraction => {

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
            width={slotWidth * getCandleScale(selectedIndex)}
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

        {candles.map((candle, index) => {

          const x = getCandleX(candle);

          const isSelected = index === selectedIndex;

          const scale = getCandleScale(index);

          const width = candleWidth * scale;
          const future = hasForecast && candle.time >= forecastStartMs;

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
            <g key={candle.time} strokeDasharray={future ? '2 1.4' : undefined}>

              {/* Тень свечи */}

              <path
                d={`M${x} ${getY(candle.high)} V${bodyTop} M${x} ${bodyTop + bodyHeight} V${getY(candle.low)}`}
                fill="none"
                stroke={color}
                strokeWidth={
                  Math.min(
                    isSelected
                      ? 1.6
                      : 0.8 + (scale - 1) * 0.4,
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
                fillOpacity={future ? 0.16 : 1}
                stroke={future ? color : undefined}
                strokeWidth={future ? (isSelected ? 1.6 : 1.1) : 0}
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
              {...getStepProps(-1)}
              disabled={selectedIndex === 0}
              aria-label="Предыдущая свеча"
              className="w-8 h-8 shrink-0 rounded-lg
                        flex items-center justify-center
                        border border-gray-200 text-gray-500
                        cursor-pointer active:bg-gray-100
                        active:scale-95 transition-transform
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
                (candleSource ? candleSource + ', ' : '') +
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
              {...getStepProps(1)}
              disabled={selectedIndex === candles.length - 1}
              aria-label="Следующая свеча"
              className="w-8 h-8 shrink-0 rounded-lg
                        flex items-center justify-center
                        border border-gray-200 text-gray-500
                        cursor-pointer active:bg-gray-100
                        active:scale-95 transition-transform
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