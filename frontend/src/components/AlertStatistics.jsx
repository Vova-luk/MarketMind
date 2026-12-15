import { useState } from 'react';

import {
  ChartNoAxesColumn,
  ChevronDown,
  ChevronRight,
  ArrowUpRight,
  ArrowDownRight,
  RefreshCw,
  BellOff,
} from 'lucide-react';

import { triggerHaptic } from '../utils/telegram';


// Количество отображаемых уведомлений

const VISIBLE_ALERTS = 3;


// Форматирование даты последнего срабатывания

function formatTriggerDate(timestamp) {
  if (!timestamp) {
    return 'Ни разу';
  }

  const date = new Date(timestamp);

  if (Number.isNaN(date.getTime())) {
    return '—';
  }

  const today = new Date();

  const yesterday = new Date();

  yesterday.setDate(
    yesterday.getDate() - 1
  );

  const time = date.toLocaleTimeString('ru-RU', {
    hour: '2-digit',
    minute: '2-digit',
  });

  if (date.toDateString() === today.toDateString()) {
    return time;
  }

  if (date.toDateString() === yesterday.toDateString()) {
    return `Вчера, ${time}`;
  }

  return date.toLocaleDateString('ru-RU', {
    day: '2-digit',
    month: 'short',
    ...(date.getFullYear() !== today.getFullYear()
      ? { year: 'numeric' }
      : {}),
  });
}


// Склонение слова "раз"

function formatTriggerCount(count) {
  const lastDigit = count % 10;
  const lastTwoDigits = count % 100;

  if (
    lastDigit >= 2 &&
    lastDigit <= 4 &&
    (lastTwoDigits < 12 || lastTwoDigits > 14)
  ) {
    return `${count} раза`;
  }

  return `${count} раз`;
}


// Разделение названия уведомления

function parseAlertName(name) {
  const parts = String(name ?? '').split(' · ');

  return {
    market: parts[0] || 'Уведомление',
    exchange: parts[1] || '',
    condition: parts.slice(2).join(' · '),
  };
}


// Круговой индикатор

function PercentageRing({ percentage }) {
  const radius = 8;

  const circumference =
    2 * Math.PI * radius;

  const offset =
    circumference * (1 - percentage / 100);

  return (
    <svg
      width="22"
      height="22"
      viewBox="0 0 22 22"
      className="shrink-0 -rotate-90"
      aria-hidden="true"
    >
      <circle
        cx="11"
        cy="11"
        r={radius}
        fill="none"
        stroke="#e5e7eb"
        strokeWidth="3"
      />

      <circle
        cx="11"
        cy="11"
        r={radius}
        fill="none"
        stroke="#3b82f6"
        strokeWidth="3"
        strokeLinecap="round"
        strokeDasharray={circumference}
        strokeDashoffset={offset}
        className="transition-all duration-500"
      />
    </svg>
  );
}


// Строка уведомления

function StatisticsRow({
  alert,
  activeTab,
  onOpenSubscription,
}) {
  const {
    market,
    exchange,
    condition,
  } = parseAlertName(alert.name);

  const isDown = condition.includes('≤');

  const DirectionIcon = isDown
    ? ArrowDownRight
    : ArrowUpRight;

  const date = formatTriggerDate(
    alert.last_triggered_at
  );

  const count = formatTriggerCount(
    alert.trigger_count
  );

  return (
    <button
      type="button"
      onClick={() =>
        onOpenSubscription(
          alert.subscription_id,
          alert.alert_id
        )
      }
      className="flex items-center w-full gap-2.5
                 py-3 text-left cursor-pointer
                 transition-colors
                 hover:bg-gray-50
                 active:bg-gray-100"
    >

      {/* Направление уведомления */}

      <span
        className={`flex items-center justify-center
                    w-8 h-8 rounded-full shrink-0 ${
          isDown
            ? 'bg-red-50 text-red-500'
            : 'bg-green-50 text-green-600'
        }`}
      >
        <DirectionIcon className="w-5 h-5" />
      </span>


      {/* Монета, биржа и условие */}

      <span className="flex flex-col min-w-0 flex-1">

        <span className="text-sm font-semibold
                         text-gray-900 truncate">
          {market}
        </span>

        <span className="text-[11px] text-gray-500
                         break-words">
          {[exchange, condition]
            .filter(Boolean)
            .join(' · ')}
        </span>

      </span>


      {/* Количество и дата срабатываний */}

      <span className="flex flex-col items-end
                       shrink-0 tabular-nums">

        <span className="text-xs font-semibold
                         text-gray-800">
          {activeTab === 'recent' ? date : count}
        </span>

        <span className="text-[11px] text-gray-400">
          {activeTab === 'recent' ? count : date}
        </span>

      </span>

      <ChevronRight
        className="w-4 h-4 text-gray-400 shrink-0"
      />

    </button>
  );
}


// Основной компонент статистики

export default function AlertStatistics({
  statistics,
  isLoading,
  error,
  onRetry,
  onOpenSubscription,
}) {
  const [isExpanded, setIsExpanded] = useState(false);

  const [activeTab, setActiveTab] = useState('recent');


  // Общее количество уведомлений

  const totalAlerts = statistics.length;


  // Общее количество срабатываний

  const totalTriggers = statistics.reduce(
    (sum, alert) => sum + alert.trigger_count,
    0
  );


  // Уведомления, которые сработали хотя бы один раз

  const triggeredAlerts = statistics.filter(
    alert => alert.trigger_count > 0
  );


  // Процент сработавших уведомлений

  const percentage = totalAlerts > 0
    ? Math.round(
        triggeredAlerts.length / totalAlerts * 100
      )
    : 0;


  // Последние срабатывания
  // Бэкенд уже возвращает их в нужном порядке

  const recentAlerts = triggeredAlerts.slice(
    0,
    VISIBLE_ALERTS
  );


  // Самые часто срабатывающие уведомления

  const frequentAlerts = [...triggeredAlerts]
    .sort(
      (a, b) => b.trigger_count - a.trigger_count
    )
    .slice(0, VISIBLE_ALERTS);


  // Список для текущей вкладки

  const visibleAlerts = activeTab === 'recent'
    ? recentAlerts
    : frequentAlerts;


  // Раскрытие статистики

  const handleToggle = () => {
    triggerHaptic('light');

    setIsExpanded(prev => !prev);
  };


  // Переключение вкладок

  const handleTabChange = tab => {
    if (activeTab === tab) return;

    triggerHaptic('light');

    setActiveTab(tab);
  };


  // Первоначальная загрузка

  if (isLoading && statistics.length === 0) {
    return (
      <div
        className="bg-white rounded-2xl
                   border border-gray-100
                   shadow-[0_2px_10px_rgba(0,0,0,0.08)]
                   p-4 animate-pulse"
      >
        <div className="h-4 w-48 bg-gray-200 rounded" />

        <div className="grid grid-cols-3 gap-3 mt-5">
          {[1, 2, 3].map(item => (
            <div
              key={item}
              className="h-11 bg-gray-100 rounded-lg"
            />
          ))}
        </div>
      </div>
    );
  }


  // Ошибка первоначальной загрузки

  if (error && statistics.length === 0) {
    return (
      <div
        className="flex items-center justify-between
                   bg-white rounded-2xl p-4
                   border border-gray-100
                   shadow-[0_2px_10px_rgba(0,0,0,0.08)]"
      >
        <span className="text-xs text-gray-500">
          Не удалось загрузить статистику
        </span>

        <button
          type="button"
          onClick={onRetry}
          className="flex items-center gap-1
                     text-xs text-blue-500
                     cursor-pointer"
        >
          <RefreshCw className="w-4 h-4" />
          Повторить
        </button>
      </div>
    );
  }


  return (
    <div
      className="bg-white rounded-2xl
                 border border-gray-100
                 shadow-[0_2px_10px_rgba(0,0,0,0.08)]
                 overflow-hidden"
    >

      {/* Основная часть статистики */}

      <button
        type="button"
        onClick={handleToggle}
        aria-expanded={isExpanded}
        aria-controls="alert-statistics-details"
        className="w-full p-4 cursor-pointer
                   text-left transition-colors
                   active:bg-gray-50"
      >

        {/* Заголовок */}

        <div className="flex items-center gap-2">

          <ChartNoAxesColumn
            className="w-5 h-5 text-blue-500"
          />

          <span className="text-sm font-semibold
                           text-gray-900">
            Статистика уведомлений
          </span>

          <ChevronDown
            className={`w-5 h-5 text-gray-400 ml-auto
                        transition-transform duration-300 ${
              isExpanded ? 'rotate-180' : ''
            }`}
          />

        </div>


        {/* Основные показатели */}

        <div
          className="grid grid-cols-[1fr_1.25fr_1fr]
                     mt-4 text-center
                     divide-x divide-gray-100
                     tabular-nums"
        >

          {/* Количество алертов */}

          <div className="flex flex-col items-center">

            <span className="text-2xl font-semibold
                             tracking-tight text-gray-900">
              {totalAlerts}
            </span>

            <span className="text-[11px] text-gray-500">
              Алертов
            </span>

          </div>


          {/* Количество срабатываний */}

          <div className="flex flex-col items-center">

            <span className="text-2xl font-semibold
                             tracking-tight text-gray-900">
              {totalTriggers.toLocaleString('ru-RU')}
            </span>

            <span className="text-[11px] text-gray-500">
              Срабатываний
            </span>

          </div>


          {/* Процент сработавших */}

          <div className="flex flex-col items-center">

            <div className="flex items-center gap-1">

              <PercentageRing
                percentage={percentage}
              />

              <span className="text-xl font-semibold
                               tracking-tight text-gray-900
                               leading-8">
                {percentage}%
              </span>

            </div>

            <span className="text-[11px] text-gray-500">
              Сработало
            </span>

          </div>

        </div>

      </button>


      {/* Ошибка фонового обновления */}

      {error && statistics.length > 0 && (
        <button
          type="button"
          onClick={onRetry}
          className="flex items-center justify-center
                     gap-1 w-full text-xs text-orange-500
                     pb-3 cursor-pointer"
        >
          <RefreshCw className="w-3.5 h-3.5" />
          Данные могли устареть. Обновить
        </button>
      )}


      {/* Раскрывающаяся часть */}

      <div
        id="alert-statistics-details"
        aria-hidden={!isExpanded}
        inert={!isExpanded}
        className={`grid transition-[grid-template-rows,opacity]
                    duration-300 ease-in-out ${
          isExpanded
            ? 'grid-rows-[1fr] opacity-100'
            : 'grid-rows-[0fr] opacity-0'
        }`}
      >

        <div className="overflow-hidden min-h-0">

          <div className="px-4 pb-2">

            {/* Пояснение процента */}

            {totalAlerts > 0 && (
              <div
                className="bg-gray-50 rounded-xl
                           px-3 py-2.5 mb-3
                           text-xs text-gray-500"
              >
                Хотя бы одно срабатывание у{' '}
                <span className="font-semibold text-gray-800">
                  {triggeredAlerts.length} из {totalAlerts}
                </span>
                {' '}алертов
              </div>
            )}


            {/* Переключатель вкладок */}

            {triggeredAlerts.length > 0 && (
              <div className="flex bg-gray-100
                              rounded-xl p-1 mb-1">

                <button
                  type="button"
                  aria-pressed={activeTab === 'recent'}
                  onClick={() => handleTabChange('recent')}
                  className={`flex-1 py-2 rounded-lg
                              text-xs font-medium
                              cursor-pointer
                              transition-all duration-200 ${
                    activeTab === 'recent'
                      ? 'bg-white shadow-sm text-gray-900'
                      : 'text-gray-500'
                  }`}
                >
                  Последние
                </button>

                <button
                  type="button"
                  aria-pressed={activeTab === 'frequent'}
                  onClick={() => handleTabChange('frequent')}
                  className={`flex-1 py-2 rounded-lg
                              text-xs font-medium
                              cursor-pointer
                              transition-all duration-200 ${
                    activeTab === 'frequent'
                      ? 'bg-white shadow-sm text-gray-900'
                      : 'text-gray-500'
                  }`}
                >
                  Самые частые
                </button>

              </div>
            )}


            {/* Список уведомлений */}

            {visibleAlerts.length > 0 ? (

              <div className="divide-y divide-gray-100">

                {visibleAlerts.map(alert => (
                  <StatisticsRow
                    key={alert.alert_id}
                    alert={alert}
                    activeTab={activeTab}
                    onOpenSubscription={onOpenSubscription}
                  />
                ))}

              </div>

            ) : (

              <div className="flex flex-col items-center
                              justify-center gap-2 py-5">

                <BellOff
                  className="w-7 h-7 text-gray-300"
                />

                <span className="text-xs text-gray-400
                                 text-center">
                  {totalAlerts === 0
                    ? 'У вас пока нет уведомлений'
                    : 'Пока ни одно уведомление не сработало'}
                </span>

              </div>

            )}

          </div>

        </div>

      </div>

    </div>
  );
}