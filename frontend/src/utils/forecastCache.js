import {
  HORIZONS,
  forecastError,
  readForecast,
} from './forecast.js';

export const FORECAST_TTL = 20_000;
const POOL_SUFFIX = ':pool:v2';

const memory = new Map();
const updates = new EventTarget();


// Формирование уникального ключа монеты пользователя

export function forecastKey({
  userId,
  subscriptionId,
  exchange,
  baseAsset,
  quoteAsset,
}) {
  const owner = userId
    ? 'user:' + userId
    : 'subscription:' + subscriptionId;

  return 'marketmind:forecast:v1:' + JSON.stringify([
    owner,
    exchange,
    baseAsset,
    quoteAsset,
  ]);
}


// Чтение данных из localStorage или оперативной памяти

function read(key) {
  try {
    const stored = JSON.parse(
      localStorage.getItem(key)
    );

    if (
      stored &&
      (
        !memory.has(key) ||
        stored.revision >= memory.get(key).revision
      )
    ) {
      return stored;
    }
  } catch {
    // В WebView хранилище может быть отключено
  }

  return memory.get(key);
}


// Проверка и преобразование прогноза

function decode(data, period, quoteAsset) {
  if (typeof data.model !== 'string') {
    throw new Error('Invalid forecast');
  }

  return {
    period,
    result: readForecast(data, period, quoteAsset),
  };
}


// Получение пула прогнозов

function loadPool(key, quoteAsset) {
  const pool = read(key + POOL_SUFFIX);

  if (
    pool?.data &&
    pool.attempts &&
    Number.isFinite(pool.expiresAt)
  ) {
    return pool;
  }

  const initial = {
    revision: 0,
    expiresAt: 0,
    data: {},
    attempts: {},
  };

  // Поддержка кэша из предыдущей версии

  const legacy = read(key);
  const legacyPool = read(key + ':pool');

  for (const period of HORIZONS) {
    const value = period.value;

    // В старом пуле только первый прогноз создавался по кнопке.
    const cached = legacyPool?.first === value && legacyPool.data?.[value]
      ? {
          data: legacyPool.data[value],
          expiresAt: legacyPool.expiresAt,
        }
      : read(key + ':' + value) ??
      (
        legacy?.data?.horizon === value
          ? legacy
          : null
      );

    if (
      !cached ||
      !Number.isFinite(cached.expiresAt)
    ) {
      continue;
    }

    try {
      decode(cached.data, period, quoteAsset);

      initial.data[value] = cached.data;

      if (cached.expiresAt > initial.expiresAt) {
        initial.expiresAt = cached.expiresAt;
        initial.first = value;
      }
    } catch {
      // Пропускаем повреждённый прогноз
    }
  }

  if (initial.first) {
    initial.attempts[initial.first] = {
      done: true,
    };
  }

  return initial;
}


// Сохранение пула прогнозов

function save(key, pool) {
  const next = {
    ...pool,
    revision: pool.revision + 1,
  };

  memory.set(key + POOL_SUFFIX, next);

  try {
    localStorage.setItem(
      key + POOL_SUFFIX,
      JSON.stringify(next)
    );
  } catch {
    // Данные остаются в оперативной памяти
  }

  updates.dispatchEvent(new Event(key));
}


// Получение сохранённых прогнозов всех периодов

export function cachedForecasts(key, quoteAsset) {
  const pool = loadPool(key, quoteAsset);

  const entries = {};

  for (const period of HORIZONS) {
    const data = pool.data[period.value];

    if (!data) continue;

    try {
      entries[period.value] = decode(
        data,
        period,
        quoteAsset
      );
    } catch {
      // Не показываем некорректные свечи
    }
  }

  return {
    ...pool,
    entries,
  };
}


// Подписка на изменения кэша

export function subscribeForecasts(key, sync) {
  function onStorage(event) {
    if (
      !event.key ||
      event.key === key + POOL_SUFFIX
    ) {
      sync();
    }
  }

  updates.addEventListener(key, sync);

  window.addEventListener(
    'storage',
    onStorage
  );

  window.addEventListener(
    'pageshow',
    sync
  );

  document.addEventListener(
    'visibilitychange',
    sync
  );

  sync();

  return () => {
    updates.removeEventListener(key, sync);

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
}


// Защита от одновременной записи между вкладками

function exclusive(key, fn) {
  const locks = globalThis.navigator?.locks;

  return locks
    ? locks.request(key, fn)
    : fn();
}


// Создание нового прогноза

export async function createForecast(
  key,
  quoteAsset,
  period,
  load
) {
  const value = period.value;

  // Резервируем запрос

  const reservation = await exclusive(key, () => {
    const pool = loadPool(key, quoteAsset);

    const now = Date.now();

    // Общий таймер монеты действует для всех периодов.
    if (
      pool.expiresAt > now ||
      pool.start?.until > now ||
      Object.values(pool.attempts).some(attempt => attempt.until > now)
    ) {
      return;
    }

    const start = {
      value,
      until: now + 45000,
      id: pool.revision + 1,
    };

    save(key, {
      ...pool,
      start,
      failure: null,
    });

    return start.id;
  });

  // Запрос уже выполняется или действует таймер

  if (!reservation) return;

  let data;
  let error;

  // Выполнение запроса к API

  try {
    data = await load();

    decode(data, period, quoteAsset);
  } catch (reason) {
    error = forecastError(reason);
  }

  // Сохранение результата

  await exclusive(key, () => {
    const pool = loadPool(key, quoteAsset);

    if (pool.start?.id !== reservation) {
      return;
    }

    if (error) {
      save(key, {
        ...pool,
        start: null,

        failure: {
          value,
          error,
        },
      });

      return;
    }

    // Каждый успешный прогноз заново запускает общий таймер.

    save(key, {
      revision: pool.revision,

      expiresAt: Date.now() + FORECAST_TTL,

      first: value,

      attempts: {
        [value]: {
          done: true,
        },
      },

      data: {
        ...pool.data,
        [value]: data,
      },
    });
  });
}
