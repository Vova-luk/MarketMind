import { HORIZONS, readForecast } from './forecast.js';

export const FORECAST_TTL = 20_000;
const memory = new Map();
const pending = new Map();

// Один ключ на рынок пользователя. Период намеренно не входит в ключ.
export function forecastKey({ userId, subscriptionId, exchange, baseAsset, quoteAsset }) {
  const owner = userId ? 'user:' + userId : 'subscription:' + subscriptionId;
  return 'marketmind:forecast:v1:' + JSON.stringify([owner, exchange, baseAsset, quoteAsset]);
}

function decode(entry, quoteAsset) {
  const period = HORIZONS.find(item => item.value === entry.data.horizon);
  if (!period || typeof entry.data.model !== 'string') throw new Error('Invalid forecast');
  return {
    period,
    expiresAt: entry.expiresAt,
    result: readForecast(entry.data, period, quoteAsset),
  };
}

export function cachedForecast(key, quoteAsset) {
  let entry = memory.get(key);
  try {
    const raw = localStorage.getItem(key);
    if (raw) {
      const stored = JSON.parse(raw);
      if (!entry || stored.expiresAt >= entry.expiresAt) entry = stored;
    }
  } catch {
    // В некоторых WebView запись в localStorage недоступна.
  }
  if (!entry) return null;
  const remaining = entry.expiresAt - Date.now();
  if (Number.isFinite(entry.expiresAt) && remaining > 0 && remaining <= FORECAST_TTL) {
    try {
      return decode(entry, quoteAsset);
    } catch {
      // Повреждённые свечи не должны блокировать создание.
    }
  }
  memory.delete(key);
  try { localStorage.removeItem(key); } catch { /* Хранилище отключено. */ }
  return null;
}

export function pendingForecast(key) {
  return pending.get(key);
}

export function createForecast(key, quoteAsset, period, load) {
  if (pending.has(key)) return pending.get(key).promise;

  async function run() {
    const existing = cachedForecast(key, quoteAsset);
    if (existing) return existing;
    const data = await load();
    if (data.horizon !== period.value) throw new Error('Unexpected horizon');
    const entry = { data, expiresAt: Date.now() + FORECAST_TTL };
    const validated = decode(entry, quoteAsset);
    memory.set(key, entry);
    try { localStorage.setItem(key, JSON.stringify(entry)); } catch { /* Кеш остаётся в памяти. */ }
    return validated;
  }

  // Вторая вкладка повторно читает кеш после завершения первого запроса.
  const locks = globalThis.navigator?.locks;
  const promise = (locks ? locks.request(key, run) : run()).finally(() => pending.delete(key));
  pending.set(key, { period, promise });
  return promise;
}