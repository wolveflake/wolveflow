import { CheckCircle2, Circle, XCircle, Clock, Loader2, Pause } from 'lucide-react';

interface StatusBadgeProps {
  status: string;
  showIcon?: boolean;
  size?: 'sm' | 'md';
}

export const StatusBadge = ({ status, showIcon = true, size = 'md' }: StatusBadgeProps) => {
  const normalizedStatus = status?.toLowerCase() || 'unknown';

  const getStatusConfig = (status: string) => {
    switch (status) {
      case 'completed':
        return {
          icon: CheckCircle2,
          animated: false,
        };
      case 'running':
        return {
          icon: Loader2,
          animated: true,
        };
      case 'failed':
        return {
          icon: XCircle,
          animated: false,
        };
      case 'paused':
        return {
          icon: Pause,
          animated: false,
        };
      case 'pending':
        return {
          icon: Clock,
          animated: true,
        };
      default:
        return {
          icon: Circle,
          animated: false,
        };
    }
  };

  const config = getStatusConfig(normalizedStatus);
  const Icon = config.icon;

  const sizeClasses = size === 'sm'
    ? 'px-2 py-0.5 text-[11px]'
    : 'px-3 py-1 text-sm';

  const iconSize = size === 'sm' ? 12 : 14;

  return (
    <span
      data-status={normalizedStatus}
      className={`wf-status ${sizeClasses}`}
      title={`Status: ${normalizedStatus}`}
    >
      {showIcon && (
        <Icon
          size={iconSize}
          className={config.animated ? 'animate-spin' : ''}
          strokeWidth={2.5}
        />
      )}
      <span className="capitalize">{normalizedStatus}</span>
    </span>
  );
};
