import { useState } from 'react';
import { Link } from 'react-router-dom';
import { CheckCircle2, XCircle, Clock, Play, ChevronDown, ChevronRight, AlertTriangle, ExternalLink } from 'lucide-react';
import type { StepInfo } from '../../types';
import { PATHS } from '../../routes/paths';
import { PermissionDeniedNotice, parsePermissionDenial } from './PermissionDeniedNotice';

interface StepInspectorProps {
  step: StepInfo;
  workflowCtime?: number;
  onClose: () => void;
}

const formatDuration = (startMs: number, endMs: number): string => {
  const diff = endMs - startMs;
  if (diff < 0) return '-';
  if (diff < 1000) return `${diff}ms`;
  if (diff < 60000) return `${(diff / 1000).toFixed(1)}s`;
  return `${(diff / 60000).toFixed(1)}m`;
};

const formatTimestamp = (ms: number): string => {
  if (!ms || isNaN(ms)) return '-';
  return new Date(typeof ms === 'string' ? parseInt(String(ms), 10) : ms).toLocaleString();
};

const StatusIcon = ({ status }: { status: string }) => {
  switch (status?.toLowerCase()) {
    case 'completed':
      return <CheckCircle2 size={16} className="text-green-600" />;
    case 'running':
      return <Play size={16} className="text-[var(--wf-accent)] animate-pulse" />;
    case 'failed':
      return <XCircle size={16} className="text-red-600" />;
    default:
      return <Clock size={16} className="text-yellow-600" />;
  }
};

const CollapsiblePayload = ({ title, payload, defaultOpen = false }: { title: string; payload: unknown; defaultOpen?: boolean }) => {
  const [open, setOpen] = useState(defaultOpen);

  if (payload === undefined || payload === null) return null;

  return (
    <div className="border border-slate-200 rounded-lg overflow-hidden">
      <button
        onClick={() => setOpen(!open)}
        className="w-full flex items-center justify-between px-3 py-2 bg-slate-50 hover:bg-slate-100 transition-colors text-left"
      >
        <span className="text-xs font-semibold text-slate-700">{title}</span>
        {open ? <ChevronDown size={14} className="text-slate-400" /> : <ChevronRight size={14} className="text-slate-400" />}
      </button>
      {open && (
        <pre className="px-3 py-2 text-xs text-slate-600 overflow-auto max-h-64 bg-white">
          {typeof payload === 'string' ? payload : JSON.stringify(payload, null, 2)}
        </pre>
      )}
    </div>
  );
};

export const StepInspector = ({ step, workflowCtime, onClose }: StepInspectorProps) => {
  // Extract error from the lambda response payload
  const lambdaError = step.outputPayload?.error;
  const lambdaResult = step.outputPayload?.result;
  const hasError = !!lambdaError;

  // A cross-team denial is the one failure whose fix lives on another page, so
  // it gets a notice that links there instead of a wall of error text.
  const denial = parsePermissionDenial(typeof lambdaError === 'string' ? lambdaError : undefined);

  // Duration: from workflow creation to step completion (mtime)
  const duration = (workflowCtime && step.mtime)
    ? formatDuration(workflowCtime, typeof step.mtime === 'string' ? parseInt(String(step.mtime), 10) : step.mtime)
    : null;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div className="flex items-center space-x-2">
          <StatusIcon status={step.status} />
          <h3 className="text-base font-semibold text-slate-900">{step.name || `Step ${step.stepId}`}</h3>
          <span className="text-xs font-medium text-slate-500 capitalize px-2 py-0.5 bg-slate-100 rounded-full">
            {step.status}
          </span>
        </div>
        <button onClick={onClose} className="text-slate-400 hover:text-slate-600 text-sm">Close</button>
      </div>

      {step.workflowId && (
        <Link
          to={PATHS.WORKFLOW_DETAIL(step.workflowId)}
          className="flex items-center justify-between gap-3 rounded-lg border border-cyan-200 bg-cyan-50 px-3 py-2 text-cyan-900 hover:border-cyan-300 hover:bg-cyan-100 transition-colors"
        >
          <div className="min-w-0">
            <p className="text-xs font-semibold">Sub-service run</p>
            <p className="truncate font-mono text-[10px] text-cyan-700">{step.workflowId}</p>
          </div>
          <ExternalLink size={14} className="shrink-0" />
        </Link>
      )}

      {/* Error Banner */}
      {denial ? (
        <PermissionDeniedNotice denial={denial} />
      ) : (
        hasError && (
          <div className="flex items-start space-x-2 bg-red-50 border border-red-200 rounded-lg px-3 py-2">
            <AlertTriangle size={14} className="text-red-600 mt-0.5 flex-shrink-0" />
            {/* break-words, not break-all: a message is prose, and breaking it
                mid-word makes it harder to read than the overflow it avoids. */}
            <p className="text-xs text-red-700 break-words">{lambdaError}</p>
          </div>
        )
      )}

      {/* Metadata */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <div>
          <p className="text-xs text-slate-500">Step ID</p>
          <p className="text-sm font-mono text-slate-900">{step.stepId}</p>
        </div>
        {duration && (
          <div>
            <p className="text-xs text-slate-500">Duration</p>
            <p className="text-sm font-mono text-slate-900">{duration}</p>
          </div>
        )}
        {step.mtime > 0 && (
          <div>
            <p className="text-xs text-slate-500">Last Updated</p>
            <p className="text-sm text-slate-900">{formatTimestamp(step.mtime)}</p>
          </div>
        )}
        {step.eventId && (
          <div>
            <p className="text-xs text-slate-500">Event ID</p>
            <p className="text-sm font-mono text-slate-700 truncate" title={step.eventId}>{step.eventId}</p>
          </div>
        )}
      </div>

      {/* Payloads */}
      <div className="space-y-2">
        {step.inputPayloads && Object.keys(step.inputPayloads).length > 0 && (
          <CollapsiblePayload title="Input Payloads" payload={step.inputPayloads} />
        )}
        {lambdaResult && (
          <CollapsiblePayload title="Output (Result)" payload={lambdaResult} />
        )}
        {hasError && (
          <CollapsiblePayload title="Full Lambda Response" payload={step.outputPayload} defaultOpen={false} />
        )}
        {!lambdaResult && !hasError && step.outputPayload && (
          <CollapsiblePayload title="Output Payload" payload={step.outputPayload} />
        )}
      </div>
    </div>
  );
};
