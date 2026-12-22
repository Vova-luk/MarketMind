export default function SegmentedControl({
  options,
  value,
  onChange,
  label,
  disabled = false,
}) {
  const activeIndex = Math.max(
    0,
    options.findIndex(option => option.value === value)
  );

  return (
    <div
      role="group"
      aria-label={label}
      className="relative grid rounded-xl segment-control bg-gray-100 p-1 isolate"
      style={{
        gridTemplateColumns:
          `repeat(${options.length}, minmax(0, 1fr))`
      }}
    >
      <div
        className="absolute inset-1 pointer-events-none"
        aria-hidden="true"
      >
        <div
          className="h-full rounded-lg bg-white shadow-sm
                     transition-transform duration-200 ease-out"
          style={{
            width: `${100 / options.length}%`,
            transform: `translateX(${activeIndex * 100}%)`,
          }}
        />
      </div>

      {options.map(option => (
        <button
          key={option.value}
          type="button"
          disabled={disabled}
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
          className={`relative z-10 flex items-center
            justify-center gap-1.5 rounded-lg px-2 py-2
            text-sm font-medium cursor-pointer disabled:cursor-default
            transition-colors ${
              value === option.value
                ? 'text-blue-500'
                : 'text-gray-500 hover:text-gray-700'
            }`}
        >
          {option.icon && (
            <option.icon className="w-4 h-4 shrink-0" />
          )}
          {option.label}
        </button>
      ))}
    </div>
  );
}