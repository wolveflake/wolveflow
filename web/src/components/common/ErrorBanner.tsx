import { X } from 'lucide-react';

interface ErrorBannerProps {
  message: string;
  onDismiss?: () => void;
}

export const ErrorBanner = ({ message, onDismiss }: ErrorBannerProps) => (
  <div
    className="rounded-lg p-3 flex items-center justify-between"
    style={{
      background: 'var(--wf-danger-bg)',
      border: '1px solid var(--wf-danger-border)',
    }}
  >
    <p className="text-xs font-medium" style={{ color: 'var(--wf-danger-text)' }}>
      {message}
    </p>
    {onDismiss && (
      <button
        onClick={onDismiss}
        className="ml-3 flex-shrink-0 transition-opacity hover:opacity-75"
        style={{ color: 'var(--wf-danger-text)' }}
      >
        <X size={14} />
      </button>
    )}
  </div>
);
