import type { ButtonHTMLAttributes, ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { Loader2 } from 'lucide-react';

const variantClasses = {
  primary:
    'wf-button-primary rounded-lg',
  secondary:
    'wf-button-secondary rounded-lg',
  danger:
    'wf-button-danger rounded-lg',
  ghost:
    'wf-button-ghost rounded-lg',
} as const;

export type ButtonVariant = keyof typeof variantClasses;

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  icon?: LucideIcon;
  loading?: boolean;
  loadingText?: string;
  children?: ReactNode;
}

export const Button = ({
  variant = 'primary',
  icon: Icon,
  loading = false,
  loadingText,
  disabled,
  className = '',
  children,
  ...rest
}: ButtonProps) => {
  const isDisabled = disabled || loading;

  return (
    <button
      disabled={isDisabled}
      className={`inline-flex min-h-9 items-center space-x-2 px-3.5 py-2 text-sm font-semibold transition-all duration-150 ${variantClasses[variant]} ${isDisabled ? 'opacity-60 pointer-events-none' : ''} ${className}`}
      {...rest}
    >
      {loading ? (
        <Loader2 size={14} className="animate-spin" />
      ) : Icon ? (
        <Icon size={14} />
      ) : null}
      {(loading && loadingText) || children ? (
        <span>{loading && loadingText ? loadingText : children}</span>
      ) : null}
    </button>
  );
};
