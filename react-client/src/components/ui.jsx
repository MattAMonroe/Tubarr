export function Button({
  children,
  variant = 'primary',
  className = '',
  ...props
}) {
  const base =
    'inline-flex items-center justify-center gap-2 border-2 border-ink px-4 py-2 ' +
    'text-[11px] font-bold uppercase tracking-caps transition-all ' +
    'active:translate-x-[3px] active:translate-y-[3px] active:shadow-none ' +
    'disabled:cursor-not-allowed disabled:opacity-50';
  const variants = {
    primary: 'bg-red text-cream shadow-brut-sm hover:bg-ink hover:border-ink',
    dark: 'bg-ink text-cream shadow-brut-sm hover:bg-red',
    ghost: 'bg-paper text-ink shadow-brut-sm hover:bg-cream',
    danger: 'bg-paper text-red border-red shadow-none hover:bg-red hover:text-cream',
  };
  return (
    <button className={`${base} ${variants[variant]} ${className}`} {...props}>
      {children}
    </button>
  );
}

export function Card({ children, className = '', accent = false }) {
  return (
    <div
      className={`relative border-2 border-ink bg-paper p-5 shadow-brut ${className}`}
    >
      {accent && (
        <span className="diag-corner absolute right-0 top-0 h-8 w-8 bg-red" />
      )}
      {children}
    </div>
  );
}

export function Field({ label, children, hint }) {
  return (
    <label className="block">
      <span className="label-caps mb-1 block">{label}</span>
      {children}
      {hint && <span className="mt-1 block text-xs text-smoke">{hint}</span>}
    </label>
  );
}

const inputClass =
  'w-full border-2 border-ink bg-cream px-3 py-2 text-sm text-ink ' +
  'placeholder:text-smoke focus:outline-none focus:shadow-brut-sm';

export function Input(props) {
  return <input className={inputClass} {...props} />;
}

export function Select({ children, ...props }) {
  return (
    <select className={inputClass} {...props}>
      {children}
    </select>
  );
}

export function Checkbox({ label, hint, checked, onChange }) {
  const box = (
    <span className="flex items-center gap-2">
      <input
        type="checkbox"
        checked={checked}
        onChange={onChange}
        className="h-4 w-4 cursor-pointer appearance-none border-2 border-ink bg-cream checked:bg-red"
      />
      <span className="label-caps-ink">{label}</span>
    </span>
  );
  if (!hint) {
    return (
      <label className="flex cursor-pointer items-center gap-2">{box}</label>
    );
  }
  return (
    <label className="block cursor-pointer">
      {box}
      <span className="mt-1 block pl-6 text-xs text-smoke">{hint}</span>
    </label>
  );
}

const badgeStyles = {
  done: 'bg-ink text-cream',
  failed: 'bg-red text-cream',
  downloading: 'bg-paper text-ink border-2 border-red',
  queued: 'bg-paper text-ink border-2 border-ink',
  running: 'bg-paper text-ink border-2 border-red',
};

export function StatusBadge({ status }) {
  return (
    <span
      className={`inline-block px-2 py-0.5 text-[10px] font-bold uppercase tracking-caps ${
        badgeStyles[status] || 'bg-paper text-ink border-2 border-ink'
      }`}
    >
      {status}
    </span>
  );
}

export function ProgressBar({ value, indeterminate = false }) {
  return (
    <div className="h-2 w-full border border-ink bg-cream">
      {indeterminate ? (
        <div className="h-full w-1/3 animate-pulse bg-red" />
      ) : (
        <div className="h-full bg-red" style={{ width: `${value || 0}%` }} />
      )}
    </div>
  );
}

const STATUS_FILTER_OPTIONS = ['', 'queued', 'downloading', 'done', 'failed'];

// StatusFilter renders video status choices as a segmented control;
// the empty value means "all statuses".
export function StatusFilter({ value, onChange }) {
  return (
    <div className="flex w-fit flex-wrap border-2 border-ink bg-paper shadow-brut-sm">
      {STATUS_FILTER_OPTIONS.map((s, i) => (
        <button
          key={s}
          type="button"
          onClick={() => onChange(s)}
          className={`px-4 py-2 text-[11px] font-bold uppercase tracking-caps transition-colors ${
            value === s ? 'bg-ink text-cream' : 'text-ink hover:bg-cream'
          } ${i > 0 ? 'border-l-2 border-ink' : ''}`}
        >
          {s === '' ? 'All' : s}
        </button>
      ))}
    </div>
  );
}

export function ErrorNote({ children }) {
  if (!children) return null;
  return (
    <div className="border-l-4 border-red bg-paper p-3 text-sm text-ink">
      {children}
    </div>
  );
}

export function Modal({ title, onClose, children, wide = false }) {
  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
      onClick={onClose}
    >
      <div
        className={`w-full border-2 border-ink bg-paper shadow-brut-red ${
          wide ? 'max-w-3xl' : 'max-w-md'
        }`}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b-2 border-ink px-5 py-3">
          <h2 className="truncate pr-3 text-lg font-extrabold uppercase tracking-tight">
            {title}
          </h2>
          <button
            onClick={onClose}
            className="shrink-0 text-xl font-bold leading-none text-smoke hover:text-red"
            aria-label="Close"
          >
            ×
          </button>
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}

export function SectionHead({ index, kicker, title, action }) {
  return (
    <div className="mb-8">
      <div className="flex items-end justify-between gap-4">
        <div>
          <p className="label-caps mb-1">
            Section {index} <span className="text-red">//</span> {kicker}
          </p>
          <h2 className="text-4xl font-extrabold uppercase tracking-tightest">
            {title}
            <span className="diag-wedge ml-3 inline-block h-4 w-16 bg-red align-middle" />
          </h2>
        </div>
        {action}
      </div>
      <div className="mt-4 h-px w-full bg-ink/20" />
    </div>
  );
}
