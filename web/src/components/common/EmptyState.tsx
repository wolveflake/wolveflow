import type { LucideIcon } from 'lucide-react';
import { Button } from './Button';

interface EmptyStateProps {
  icon: LucideIcon;
  title: string;
  description: string;
  actionLabel?: string;
  onAction?: () => void;
  actionIcon?: LucideIcon;
  secondaryActionLabel?: string;
  onSecondaryAction?: () => void;
  secondaryActionIcon?: LucideIcon;
}

export const EmptyState = ({
  icon: Icon,
  title,
  description,
  actionLabel,
  onAction,
  actionIcon,
  secondaryActionLabel,
  onSecondaryAction,
  secondaryActionIcon,
}: EmptyStateProps) => (
  <div className="wf-app-card p-14 text-center">
    <div className="max-w-md mx-auto">
      <div className="wf-empty-icon mx-auto">
        <Icon size={24} />
      </div>
      <h3 className="mb-3 text-2xl font-bold text-slate-900">
        {title}
      </h3>
      <p className="mb-8 mx-auto max-w-sm text-[15px] leading-relaxed text-slate-500">
        {description}
      </p>
      {(actionLabel && onAction) || (secondaryActionLabel && onSecondaryAction) ? (
        <div className="flex flex-wrap items-center justify-center gap-3">
          {actionLabel && onAction && (
            <Button
              variant="primary"
              icon={actionIcon}
              onClick={onAction}
              className="inline-flex"
            >
              {actionLabel}
            </Button>
          )}
          {secondaryActionLabel && onSecondaryAction && (
            <Button
              variant="secondary"
              icon={secondaryActionIcon}
              onClick={onSecondaryAction}
              className="inline-flex"
            >
              {secondaryActionLabel}
            </Button>
          )}
        </div>
      ) : null}
    </div>
  </div>
);
