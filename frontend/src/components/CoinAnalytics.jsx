import { useEffect, useState } from 'react';
import { Clock3, LoaderCircle, Sparkles } from 'lucide-react';

import { getSubscriptionForecastApi } from '../api/marketApi';

import {
  HORIZONS,
  forecastError,
  formatPrice,
  formatTime,
} from '../utils/forecast';

import {
  cachedForecast,
  createForecast,
  forecastKey,
  pendingForecast,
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
        timer = setTimeout(check, expiresAt - now);
      }
    }

    check();

    window.addEventListener('pageshow', check);

    document.addEventListener(
      'visibilitychange',
      check
    );

    return () => {
      clearTimeout(timer);

      window.removeEventListener('pageshow', check);

      document.removeEventListener(
        'visibilitychange',
        check
      );
    };
  }, [expiresAt]);

  return Boolean(expiresAt && expiresAt > unlockedAt);
}


// Кнопка создания прогноза или таймер

function ForecastAction({
  expiresAt,
  locked,
  busy,
  onCreate,
}) {
  if (locked) {
    return <Countdown expiresAt={expiresAt} />;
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
      <Clock3 size={16} aria-hidden="true" />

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
  const key = forecastKey({
    userId: getTelegramUser().userId,
    subscriptionId,
    exchange,
    baseAsset,
    quoteAsset,
  });

  // Последний полученный прогноз

  const [entry, setEntry] = useState(() =>
    cachedForecast(key, quoteAsset)
  );

  // Текущий запрос к API

  const [job, setJob] = useState(() =>
    pendingForecast(key)
  );

  // Выбранный период

  const [selected, setSelected] = useState(
    () => entry?.period ?? job?.period ?? HORIZONS[0]
  );

  const [error, setError] = useState('');

  // Блокировка повторного создания прогноза

  const locked = useCooldown(entry?.expiresAt);

  const period =
    job?.period ??
    (locked ? entry.period : selected);


  // Сохранение полученного результата

  function showResult(value) {
    setEntry(value);
    setSelected(value.period);
    setError('');
  }


  // Обработка запроса к API

  useEffect(() => {
    if (!job) return;

    let active = true;

    job.promise
      .then(value => {
        if (active) {
          showResult(value);
        }
      })
      .catch(reason => {
        if (active) {
          setError(forecastError(reason));
        }
      })
      .finally(() => {
        if (active) {
          setJob(undefined);
        }
      });

    return () => {
      active = false;
    };
  }, [job]);


  // Синхронизация прогноза между вкладками

  useEffect(() => {
    const sync = () => {
      const fresh = cachedForecast(key, quoteAsset);

      // Обновляем график только при наличии
      // более свежего прогноза

      if (
        fresh &&
        (!entry || fresh.expiresAt > entry.expiresAt)
      ) {
        showResult(fresh);
      }
    };

    const onStorage = event => {
      if (event.key === key || event.key === null) {
        sync();
      }
    };

    window.addEventListener('storage', onStorage);
    window.addEventListener('pageshow', sync);

    document.addEventListener(
      'visibilitychange',
      sync
    );

    return () => {
      window.removeEventListener(
        'storage',
        onStorage
      );

      window.removeEventListener(
        'pageshow',
        sync
      );

      document.removeEventListener(
        'visibilitychange',
        sync
      );
    };
  }, [entry, key, quoteAsset]);


  // Создание прогноза

  function submit() {
    if (job || locked) return;

    triggerHaptic('light');

    setError('');

    const promise = createForecast(
      key,
      quoteAsset,
      period,
      () =>
        getSubscriptionForecastApi(
          subscriptionId,
          period.value
        )
    );

    promise.catch(() => {});

    setJob({
      period,
      promise,
    });
  }


  // Кнопка создания или таймер

  const action = (
    <ForecastAction
      expiresAt={entry?.expiresAt}
      locked={locked}
      busy={Boolean(job)}
      onCreate={submit}
    />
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
          Свеча · {period.unit}
        </span>
      </div>


      {/* Выбор периода */}

      <SegmentedControl
        options={HORIZONS}
        value={period.value}
        label="Период прогноза"
        disabled={Boolean(job || locked)}
        onChange={value => {
          setSelected(
            HORIZONS.find(item => item.value === value)
          );

          setError('');
        }}
      />


      {/* Результат прогноза */}

      {entry ? (
        <ForecastResult
          key={entry.expiresAt}
          entry={entry}
          quoteAsset={quoteAsset}
        >
          {action}
        </ForecastResult>
      ) : (
        <div className="mt-4">
          {action}

          <p
            className="mt-2 text-center
                       text-xs text-gray-500"
          >
            Один прогноз на монету раз в 20 секунд
          </p>
        </div>
      )}


      {/* Ошибка запроса */}

      {error && (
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