import { CheckCircle2, XCircle, Clock, Circle, Play, Pause } from 'lucide-react';
import type { WorkflowState } from '../../types';

interface TimelineViewerProps {
  workflow: WorkflowState;
  selectedStepId?: number | null;
  onStepClick?: (stepId: number) => void;
}

export const TimelineViewer = ({ workflow, selectedStepId, onStepClick }: TimelineViewerProps) => {
  const steps = workflow.steps ? Object.values(workflow.steps).sort((a, b) => a.stepId - b.stepId) : [];

  const getStepIcon = (status: string) => {
    switch (status?.toLowerCase()) {
      case 'completed':
        return { Icon: CheckCircle2, className: 'text-green-600 bg-green-100' };
      case 'running':
        return { Icon: Play, className: 'text-[var(--wf-accent)] bg-[var(--wf-primary-soft-bg)] animate-pulse' };
      case 'failed':
        return { Icon: XCircle, className: 'text-red-600 bg-red-100' };
      case 'paused':
        return { Icon: Pause, className: 'text-amber-600 bg-amber-100' };
      case 'pending':
        return { Icon: Clock, className: 'text-yellow-600 bg-yellow-100' };
      default:
        return { Icon: Circle, className: 'text-slate-400 bg-slate-100' };
    }
  };

  const getStepLineColor = (status: string, nextStatus?: string) => {
    if (status?.toLowerCase() === 'completed' && nextStatus) {
      return 'bg-green-300';
    }
    if (status?.toLowerCase() === 'running') {
      return 'bg-[var(--wf-accent-soft)]';
    }
    if (status?.toLowerCase() === 'failed') {
      return 'bg-red-300';
    }
    if (status?.toLowerCase() === 'paused') {
      return 'bg-amber-300';
    }
    return 'bg-slate-200';
  };

  const formatTimestamp = (timestamp: number) => {
    const ms = typeof timestamp === 'string' ? parseInt(timestamp, 10) : timestamp;
    if (isNaN(ms)) return '-';
    return new Date(ms).toLocaleString();
  };

  if (!steps || steps.length === 0) {
    return (
      <div className="text-center py-8 text-slate-500">
        <p className="text-sm">No service steps available</p>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Timeline */}
      <div className="relative">
        {/* Steps */}
        <div className="flex items-start justify-between">
          {steps.map((step, index) => {
            const { Icon, className } = getStepIcon(step.status);
            const isLast = index === steps.length - 1;
            const nextStep = !isLast ? steps[index + 1] : undefined;
            const isSelected = selectedStepId === step.stepId;

            return (
              <div key={step.stepId} className="flex items-start flex-1">
                {/* Step Circle and Info */}
                <div className="flex flex-col items-center">
                  {/* Icon */}
                  <div
                    className={`w-10 h-10 rounded-full flex items-center justify-center cursor-pointer transition-all ${className}`}
                    onClick={() => onStepClick?.(step.stepId)}
                    title="Click to inspect step"
                    style={{
                      boxShadow: isSelected
                        ? '0 0 0 2px var(--wf-dag-selected-border), 0 0 0 6px var(--wf-dag-selected-ring), 0 0 20px var(--wf-dag-selected-glow)'
                        : undefined,
                    }}
                  >
                    <Icon size={20} strokeWidth={2.5} />
                  </div>

                  {/* Step Info */}
                  <div className="mt-3 text-center max-w-[120px]">
                    <p
                      className={`text-xs font-semibold truncate ${
                        isSelected ? 'text-[var(--wf-dag-selected-border)]' : 'text-slate-900'
                      }`}
                      title={step.name}
                    >
                      {step.name}
                    </p>
                    <p className="text-xs text-slate-500 mt-1 capitalize">{step.status}</p>
                    {isSelected && (
                      <p className="mt-1 text-[11px] font-semibold uppercase tracking-[0.12em] text-[var(--wf-dag-selected-border)]">
                        Selected
                      </p>
                    )}
                    {step.outputPayload?.error && (
                      <p className="text-xs text-red-600 mt-1 truncate" title={step.outputPayload.error}>
                        {step.outputPayload.error}
                      </p>
                    )}
                    {step.mtime > 0 && (
                      <p className="text-xs text-slate-400 mt-1" title={formatTimestamp(step.mtime)}>
                        {new Date(typeof step.mtime === 'string' ? parseInt(String(step.mtime), 10) : step.mtime).toLocaleTimeString()}
                      </p>
                    )}
                  </div>
                </div>

                {/* Connecting Line */}
                {!isLast && (
                  <div className="flex-1 mt-5 mx-2">
                    <div
                      className={`h-0.5 ${getStepLineColor(step.status, nextStep?.status)}`}
                    ></div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </div>

      {/* Legend */}
      <div className="flex items-center justify-center space-x-6 pt-4 border-t border-slate-200">
        <div className="flex items-center space-x-2">
          <div className="w-3 h-3 rounded-full bg-green-100 border-2 border-green-600"></div>
          <span className="text-xs text-slate-600">Completed</span>
        </div>
        <div className="flex items-center space-x-2">
          <div className="w-3 h-3 rounded-full bg-[var(--wf-primary-soft-bg)] border-2 border-[var(--wf-accent)]"></div>
          <span className="text-xs text-slate-600">Running</span>
        </div>
        <div className="flex items-center space-x-2">
          <div className="w-3 h-3 rounded-full bg-red-100 border-2 border-red-600"></div>
          <span className="text-xs text-slate-600">Failed</span>
        </div>
        <div className="flex items-center space-x-2">
          <div className="w-3 h-3 rounded-full bg-amber-100 border-2 border-amber-600"></div>
          <span className="text-xs text-slate-600">Paused</span>
        </div>
        <div className="flex items-center space-x-2">
          <div className="w-3 h-3 rounded-full bg-yellow-100 border-2 border-yellow-600"></div>
          <span className="text-xs text-slate-600">Pending</span>
        </div>
      </div>
    </div>
  );
};
