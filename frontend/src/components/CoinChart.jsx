import { useEffect, useRef, useState } from 'react';

import {
  ChevronLeft,
  ChevronRight,
  RefreshCw,
} from 'lucide-react';

import { getSubscriptionCandlesApi } from '../api/marketApi';

import SegmentedControl from './SegmentedControl';
import CandlePlot from './CandlePlot';


const RANGES = [
  { value: '1d', label: '24 ч' },
  { value: '7d', label: '7 д' },
  { value: '30d', label: '30 д' },
];


const INTERVAL_LABELS = {
  '5m': '5 мин',
  '1h': '1 час',
  '4h': '4 часа',
};


const DAY_MS = 24 * 60 * 60 * 1000;


function formatDate(timestamp) {
  return new Date(timestamp).toLocaleString('ru-RU', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}


export default function CoinChart({
  subscriptionId,
  quoteAsset,
}) {

  // Параметры запроса

  const [query, setQuery] = useState({
    range: '1d',
    startMs: undefined,
  });


  // Ответ сервера

  const [page, setPage] = useState(null);


  // Состояния загрузки и ошибки

  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState('');


  // Начало последнего доступного окна

  const latestStart = useRef(null);


  // Запрос данных с сервера

  useEffect(() => {

    const controller = new AbortController();

    setIsLoading(true);
    setError('');
    setPage(null);

    getSubscriptionCandlesApi(
      subscriptionId,
      query.range,
      query.startMs,
      controller.signal
    )

      .then(data => {

        if (controller.signal.aborted) return;

        if (
          !Array.isArray(data?.candles) ||
          !Number.isFinite(data.start_ms) ||
          !Number.isFinite(data.window_ms) ||
          data.window_ms <= 0 ||
          !INTERVAL_LABELS[data.interval]
        ) {
          throw new Error('Некорректный ответ API');
        }


        // Запоминаем границу самого свежего окна

        if (query.startMs === undefined) {
          latestStart.current = data.start_ms;
        }

        setPage(data);
      })

      .catch(error => {

        if (controller.signal.aborted) return;

        console.error('Ошибка получения свечей:', error);

        setError('Не удалось загрузить график');
      })

      .finally(() => {

        if (!controller.signal.aborted) {
          setIsLoading(false);
        }

      });


    // Отменяем устаревший запрос

    return () => controller.abort();

  }, [subscriptionId, query]);


  // Отправка нового запроса

  const loadPage = (range, startMs) => {
    setIsLoading(true);
    setError('');
    setPage(null);

    setQuery({
      range,
      startMs,
    });
  };


  // Переключение временного периода

  const handleRangeChange = range => {

    if (range === query.range) return;

    latestStart.current = null;

    loadPage(range, undefined);
  };


  // Переход к предыдущему окну

  const handlePrevious = () => {

    if (!page || !page.has_older) return;

    const previousStart =
      page.start_ms - page.window_ms;

    if (previousStart < 0) return;

    loadPage(query.range, previousStart);
  };


  // Переход к следующему окну

  const handleNext = () => {

    if (!page || latestStart.current === null) return;

    const nextStart =
      page.start_ms + page.window_ms;

    if (nextStart > latestStart.current) return;

    loadPage(query.range, nextStart);
  };


  // Обновление графика до актуального окна

  const handleRefresh = () => {
    loadPage(query.range, undefined);
  };


  // Доступность стрелки влево

  const canGoBack =
    !isLoading &&
    page?.has_older &&
    page.start_ms - page.window_ms >= 0;


  // Доступность стрелки вправо

  const canGoForward =
    !isLoading &&
    page !== null &&
    latestStart.current !== null &&
    page.start_ms + page.window_ms <= latestStart.current;


  // Количество дней от последнего окна

  const daysAgo =
    page && latestStart.current !== null
      ? Math.max(
          0,
          Math.round(
            (latestStart.current - page.start_ms) / DAY_MS
          )
        )
      : 0;


  return (
    <div className="space-y-4">

      {/* Заголовок и кнопка обновления */}

      <div className="flex items-center justify-between">

        <h3 className="text-xl font-normal text-black">
          История цены
        </h3>

        <button
          type="button"
          onClick={handleRefresh}
          disabled={isLoading}
          aria-label="Обновить график"
          className="p-1 text-gray-400
                     hover:text-blue-500 cursor-pointer
                     disabled:opacity-40"
        >

          <RefreshCw
            className={`w-4 h-4 ${
              isLoading ? 'animate-spin' : ''
            }`}
          />

        </button>

      </div>


      {/* Переключатель временного периода */}

      <SegmentedControl
        options={RANGES}
        value={query.range}
        onChange={handleRangeChange}
        label="Период графика"
      />


      {/* Карточка графика */}

      <div
        className="rounded-2xl border
                   border-gray-200 bg-white p-3"
        aria-busy={isLoading}
      >

        {/* Интервал свечей и легенда */}

        <div className="flex items-center justify-between gap-2">

          <span className="text-xs text-gray-600">

            {page
              ? `Свечи · ${INTERVAL_LABELS[page.interval]}`
              : 'Японские свечи'}

          </span>

          <div className="flex items-center gap-2 text-[10px]">

            <span className="flex items-center
                             gap-1 text-green-600">

              <span className="w-1.5 h-1.5
                               rounded-full bg-green-600" />

              Рост

            </span>

            <span className="flex items-center
                             gap-1 text-red-500">

              <span className="w-1.5 h-1.5
                               rounded-full bg-red-500" />

              Падение

            </span>

          </div>

        </div>


        {/* Состояние загрузки */}

        {isLoading ? (

          <div className="h-64 flex flex-col
                          items-center justify-center
                          gap-3 text-gray-400 text-sm">

            <div className="w-6 h-6 rounded-full
                            border-2 border-gray-200
                            border-t-blue-500 animate-spin" />

            Загрузка графика...

          </div>

        ) : error ? (

          /* Ошибка запроса */

          <div
            role="alert"
            className="h-64 flex flex-col
                       items-center justify-center gap-3"
          >

            <p className="text-sm text-gray-500">
              {error}
            </p>

            <button
              type="button"
              onClick={() =>
                loadPage(query.range, query.startMs)
              }
              className="bg-blue-500 text-white
                         rounded-lg px-4 py-2
                         text-xs cursor-pointer"
            >
              Повторить
            </button>

          </div>

        ) : (

          /* Отрисовка свечного графика */

          page && (
            <CandlePlot
              key={`${query.range}:${page.start_ms}`}
              page={page}
              range={query.range}
              quoteAsset={quoteAsset}
            />
          )

        )}

      </div>


      {/* Стрелки переключения исторического окна */}

      <div className="flex items-center justify-between gap-2">

        {/* Предыдущий период */}

        <button
          type="button"
          onClick={handlePrevious}
          disabled={!canGoBack}
          aria-label="Предыдущий период"
          className="w-9 h-9 flex items-center
                     justify-center rounded-xl
                     border border-gray-200
                     text-gray-700 cursor-pointer
                     disabled:opacity-30
                     disabled:cursor-default"
        >

          <ChevronLeft className="w-5 h-5" />

        </button>


        {/* Информация об историческом периоде */}

        <div className="flex flex-col items-center
                        gap-1 text-center">

          <span className="text-[11px] text-gray-500">

            {isLoading
              ? 'Загрузка...'
              : page
                ? daysAgo === 0
                  ? 'Последний период'
                  : `${daysAgo} дн. назад`
                : 'Период недоступен'}

          </span>

          <span className="text-sm text-gray-700">
            История котировок
          </span>

          {page && (
            <span className="text-[10px] text-gray-400">
              {formatDate(page.start_ms)}
              {' — '}
              {formatDate(page.start_ms + page.window_ms)}
            </span>
          )}

        </div>


        {/* Следующий период */}

        <button
          type="button"
          onClick={handleNext}
          disabled={!canGoForward}
          aria-label="Следующий период"
          className="w-9 h-9 flex items-center
                     justify-center rounded-xl
                     border border-gray-200
                     text-gray-700 cursor-pointer
                     disabled:opacity-30
                     disabled:cursor-default"
        >

          <ChevronRight className="w-5 h-5" />

        </button>

      </div>

    </div>
  );
}