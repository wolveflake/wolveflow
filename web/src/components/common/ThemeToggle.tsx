import { Laptop, Moon, Sun } from 'lucide-react';
import { useTheme, type ThemeMode } from '../../contexts/ThemeContext';

const themeOptions: Array<{
  value: ThemeMode;
  label: string;
  icon: typeof Sun;
}> = [
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
  { value: 'system', label: 'System', icon: Laptop },
];

interface ThemeToggleProps {
  compact?: boolean;
}

export const ThemeToggle = ({ compact = false }: ThemeToggleProps) => {
  const { theme, resolvedTheme, setTheme } = useTheme();

  return (
    <div
      className={`inline-flex items-center rounded-xl border border-[var(--wf-app-border)] bg-[var(--wf-app-surface)] p-1 shadow-[var(--wf-shadow-sm)] ${
        compact ? 'gap-0.5' : 'gap-1'
      }`}
      aria-label="Theme mode"
      role="group"
    >
      {themeOptions.map(({ value, label, icon: Icon }) => {
        const selected = theme === value;

        return (
          <button
            key={value}
            type="button"
            onClick={() => setTheme(value)}
            className={`inline-flex items-center rounded-lg transition-colors ${
              compact ? 'h-9 w-9 justify-center' : 'gap-2 px-3 py-2 text-sm font-medium'
            } ${
              selected
                ? 'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)]'
                : 'text-[var(--wf-app-text-muted)] hover:bg-[var(--wf-hover-muted)] hover:text-[var(--wf-app-text)]'
            }`}
            aria-pressed={selected}
            aria-label={`${label} mode${value === 'system' ? `, currently ${resolvedTheme}` : ''}`}
            title={`${label}${value === 'system' ? ` (${resolvedTheme})` : ''}`}
          >
            <Icon size={compact ? 16 : 15} />
            {!compact && <span>{label}</span>}
          </button>
        );
      })}
    </div>
  );
};
