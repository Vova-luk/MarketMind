import { useEffect, useState } from 'react';

import {
  Clock3,
  LoaderCircle,
  Sparkles,
} from 'lucide-react';

import {
  getSubscriptionForecastApi,
} from '../api/marketApi';

import {
  HORIZONS,
  formatPrice,
  formatTime,
} from '../utils/forecast';

import {
  cachedForecasts,
  createForecast,
  forecastKey,
  subscribeForecasts,
} from '../utils/forecastCache';

import {
  getTelegramUser,
  triggerHaptic,
} from '../utils/telegram';

import ForecastChart from './ForecastChart';
import SegmentedControl from './SegmentedControl';


// Проверка доступности создания нового прогноза

function useCooldown(expiresAt) {
  const [unlockedAt, setUnlockedAt] = useState(Date.now);

  useEffect(() => {
    if (!expiresAt) return;

    let timer;

    function check() {
      clearTimeout(timer);

      const now = Date.now();

      if (now >= expiresAt) {
        setUnlockedAt(now);
      } else {
        timer = setTimeout(
          check,
          expiresAt - now
        );
      }
    }

    check();

    window.addEventListener(
      'pageshow',
      check
    );

    document.addEventListener(
      'visibilitychange',
      check
    );

    return () => {
      clearTimeout(timer);

      window.removeEventListener(
        'pageshow',
        check
      );

      document.removeEventListener(
        'visibilitychange',
        check
      );
    };
  }, [expiresAt]);

  return Boolean(
    expiresAt && expiresAt > unlockedAt
  );
}


// Кнопка создания прогноза или таймер

function ForecastAction({
  expiresAt,
  locked,
  busy,
  onCreate,
}) {
  if (locked) {
    return (
      <Countdown expiresAt={expiresAt} />
    );
  }

  return (
    <button
      type="button"
      disabled={busy}
      onClick={onCreate}
      className="mt-3 flex min-h-12 w-full
                 items-center justify-center gap-2
                 rounded-2xl bg-blue-500 px-3 py-3
                 font-medium text-white
                 hover:bg-blue-600
                 disabled:opacity-70"
    >
      {busy ? (
        <LoaderCircle
          className="size-5 motion-safe:animate-spin"
        />
      ) : (
        <Sparkles className="size-5" />
      )}

      {busy
        ? 'Создаём прогноз…'
        : expiresAt
          ? 'Создать новый прогноз'
          : 'Создать'}
    </button>
  );
}


// Таймер обратного отсчёта

function Countdown({ expiresAt }) {
  const [now, setNow] = useState(Date.now);

  useEffect(() => {
    const id = setInterval(() => {
      setNow(Date.now());
    }, 1000);

    return () => clearInterval(id);
  }, []);

  const left = Math.max(
    0,
    Math.ceil((expiresAt - now) / 1000)
  );

  const timer =
    Math.floor(left / 60) +
    ':' +
    String(left % 60).padStart(2, '0');

  return (
    <div
      className="mt-3 flex items-center
                 justify-between gap-2
                 rounded-xl bg-blue-50
                 px-3 py-2.5 text-sm text-blue-700"
    >
      <Clock3
        size={16}
        aria-hidden="true"
      />

      <span className="flex-1">
        Можно создать через
      </span>

      <span
        role="timer"
        className="tabular-nums font-semibold"
      >
        {timer}
      </span>
    </div>
  );
}


// Отображение полученного прогноза

function ForecastResult({
  entry,
  quoteAsset,
  children,
}) {
  const { period, result } = entry;

  const {
    close,
    percent,
    baseline,
    end,
    model,
  } = result;

  const change = (percent / 100).toLocaleString(
    'ru-RU',
    {
      style: 'percent',
      signDisplay: 'exceptZero',
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }
  );

  const color =
    percent < -0.005
      ? 'text-rose-600 bg-rose-50'
      : percent >= 0.005
        ? 'text-emerald-700 bg-emerald-50'
        : 'text-gray-600 bg-gray-100';

  return (
    <div className="mt-4">

      {/* Карточка прогноза */}

      <div
        className="rounded-2xl border
                   border-gray-200 px-3
                   py-3 shadow-xs"
      >
        <p className="text-xs text-gray-500">
          Прогноз цены на {formatTime(end)}
          {' '}
          {period.label}
        </p>

        {/* Прогнозируемая стоимость */}

        <div
          className="mt-1 flex flex-wrap
                     items-center gap-2"
        >
          <strong
            className="text-[21px] font-semibold
                       tracking-tight tabular-nums
                       text-gray-950"
          >
            {formatPrice(close)} {quoteAsset}
          </strong>

          <span
            className={`rounded-lg px-2 py-1
                        text-xs font-semibold
                        tabular-nums ${color}`}
          >
            {change}
          </span>
        </div>

        {/* Последняя реальная стоимость */}

        <p className="mt-1 text-xs text-gray-500">
          Данные на {formatTime(result.asOf)}
          <br />
          Последнее закрытие: {formatPrice(baseline)}
          {' '}
          {quoteAsset}
        </p>

        {/* График с прогнозируемыми свечами */}

        <ForecastChart
          result={result}
          period={period}
          quoteAsset={quoteAsset}
        />
      </div>

      {/* Таймер или кнопка нового прогноза */}

      {children}

      <p className="mt-2 text-xs leading-5 text-gray-500">
        {model} Фактическая цена может отличаться.
      </p>
    </div>
  );
}


// Основной компонент аналитики

export default function CoinAnalytics({
  subscriptionId,
  exchange,
  baseAsset,
  quoteAsset,
}) {
  // Уникальный ключ монеты пользователя

  const key = forecastKey({
    userId: getTelegramUser().userId,
    subscriptionId,
    exchange,
    baseAsset,
    quoteAsset,
  });

  // Получение сохранённого пула прогнозов

  const [pool, setPool] = useState(
    () => cachedForecasts(key, quoteAsset)
  );

  // Восстановление выбранного периода

  const [period, setPeriod] = useState(() => {
    let selected;

    try {
      selected = sessionStorage.getItem(
        key + ':selected'
      );
    } catch {
      // WebView
    }

    const value =
      selected ??
      pool.start?.value ??
      pool.first;

    return (
      HORIZONS.find(
        item => item.value === value
      ) ?? HORIZONS[0]
    );
  });

  // Данные текущего пула

  const {
    expiresAt,
    attempts,
    entries,
    start,
    failure,
  } = pool;

  // Общий таймер всех периодов монеты

  const locked = useCooldown(expiresAt);

  // Создание нового пула

  const starting = useCooldown(start?.until);

  // Состояние запроса выбранного периода

  const attempt = attempts[period.value];

  const pending = useCooldown(attempt?.until);

  const loading =
    (locked && !attempt) || pending;

  // Ошибка выбранного периода

  const error =
    failure?.value === period.value
      ? failure.error
      : attempt?.error;

  // Прогноз выбранного периода

  const entry = entries[period.value];


  // Подписка на обновление кэша

  useEffect(() => {
    return subscribeForecasts(key, () => {
      setPool(
        cachedForecasts(key, quoteAsset)
      );
    });
  }, [key, quoteAsset]);


  // Автоматическая загрузка прогноза
  // при переключении периода

  useEffect(() => {
    // Если пул неактивен или запрос уже был,
    // повторное обращение к API не выполняется

    if (!locked || attempt) return;

    createForecast(
      key,
      quoteAsset,
      period,

      () =>
        getSubscriptionForecastApi(
          subscriptionId,
          period.value
        ),

      expiresAt
    );
  }, [
    locked,
    attempt,
    key,
    quoteAsset,
    period,
    subscriptionId,
    expiresAt,
  ]);


  // Переключение периода прогноза

  function selectPeriod(value) {
    setPeriod(
      HORIZONS.find(
        item => item.value === value
      )
    );

    try {
      sessionStorage.setItem(
        key + ':selected',
        value
      );
    } catch {
      // WebView
    }
  }


  // Создание нового пула прогнозов

  function submit() {
    if (starting || locked) return;

    triggerHaptic('light');

    createForecast(
      key,
      quoteAsset,
      period,

      () =>
        getSubscriptionForecastApi(
          subscriptionId,
          period.value
        )
    );
  }


  // Отображение состояния загрузки,
  // таймера или кнопки создания прогноза

  const action = (
    <>
      {entry && !attempt?.done && (
        <p className="mt-2 text-xs text-gray-500">
          Показан предыдущий прогноз
        </p>
      )}

      {loading && !starting && (
        <p
          role="status"
          className="mt-3 text-center
                     text-sm text-gray-500"
        >
          Загружаем прогноз на {period.label}…
        </p>
      )}

      {!entry && pool.first && !locked && !starting ? (
        <div
          className="mt-3 text-center
                     text-sm text-gray-500"
        >
          {!pending && (
            <p>
              Для этого периода нет сохранённого прогноза
            </p>
          )}

          <button
            type="button"
            className="mt-2 text-blue-600"
            onClick={() => selectPeriod(pool.first)}
          >
            Открыть прогноз на{' '}
            {entries[pool.first]?.period.label}
          </button>
        </div>
      ) : (
        <ForecastAction
          expiresAt={expiresAt}
          locked={locked}
          busy={starting}
          onCreate={submit}
        />
      )}
    </>
  );


  return (
    <section aria-label="Аналитика монеты">

      {/* Заголовок */}

      <div
        className="mb-2 flex items-center
                   justify-between gap-2"
      >
        <h3
          className="text-base font-medium
                     text-gray-950"
        >
          Период прогноза
        </h3>

        <span className="text-xs text-gray-500">
          Свеча за {period.unit}
        </span>
      </div>


      {/* Выбор периода */}

      <SegmentedControl
        options={HORIZONS}
        value={period.value}
        label="Период прогноза"
        onChange={selectPeriod}
      />


      {/* Результат прогноза */}

      {entry ? (
        <ForecastResult
          key={
            period.value +
            expiresAt +
            entry.result.asOf
          }
          entry={entry}
          quoteAsset={quoteAsset}
        >
          {action}
        </ForecastResult>
      ) : (
        <div className="mt-4">
          {action}

          {!expiresAt && !starting && (
            <p
              className="mt-2 text-center
                         text-xs text-gray-500"
            >
              Другие периоды загрузятся при переключении
            </p>
          )}
        </div>
      )}


      {/* Ошибка запроса */}

      {error && !starting && (
        <p
          role="alert"
          className="mt-3 text-sm text-red-600"
        >
          {error}
        </p>
      )}

    </section>
  );
}