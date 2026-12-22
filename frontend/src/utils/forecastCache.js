import {
  HORIZONS,
  forecastError,
  readForecast,
} from './forecast.js';

export const FORECAST_TTL = 20_000;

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
  const pool = read(key + ':pool');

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

  for (const period of HORIZONS) {
    const value = period.value;

    const cached =
      read(key + ':' + value) ??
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

  memory.set(key + ':pool', next);

  try {
    localStorage.setItem(
      key + ':pool',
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
      event.key === key + ':pool'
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
  load,
  poolId = null
) {
  const value = period.value;

  // Определяем, создаётся ли новый пул

  const starting = poolId === null;

  // Резервируем запрос

  const reservation = await exclusive(key, () => {
    const pool = loadPool(key, quoteAsset);

    const now = Date.now();

    // Создание нового пула прогнозов

    if (starting) {
      if (
        pool.expiresAt > now ||
        pool.start?.until > now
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
    }

    // Получение прогноза внутри текущего пула

    if (
      pool.expiresAt !== poolId ||
      now >= poolId ||
      pool.attempts[value]
    ) {
      return;
    }

    const attempts = {
      ...pool.attempts,

      [value]: {
        until: now + 45000,
      },
    };

    save(key, {
      ...pool,
      attempts,
    });

    return poolId;
  });

  // Запрос уже выполняется или был выполнен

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

    // Обработка первого прогноза нового пула

    if (starting) {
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

      // Только первый успешный прогноз запускает таймер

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

      return;
    }

    // Запоздалый ответ не должен менять следующий пул

    if (pool.expiresAt !== reservation) {
      return;
    }

    // Сохраняем прогноз другого периода
    // без изменения общего таймера

    save(key, {
      ...pool,

      attempts: {
        ...pool.attempts,

        [value]: error
          ? { error }
          : { done: true },
      },

      data: error
        ? pool.data
        : {
            ...pool.data,
            [value]: data,
          },
    });
  });
}