import { useState, useCallback } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import { useWorkflowState, useWorkflows } from '../hooks';
import { DAGViewer } from '../components/dag/DAGViewer';
import { TimelineViewer } from '../components/timeline/TimelineViewer';
import { StateInspector } from '../components/inspector/StateInspector';
import { StepInspector } from '../components/inspector/StepInspector';
import {
  PermissionDeniedNotice,
  parsePermissionDenial,
} from '../components/inspector/PermissionDeniedNotice';
import { TraceViewer } from '../components/trace/TraceViewer';
import { Breadcrumbs } from '../components/navigation/Breadcrumbs';
import { StatusBadge } from '../components/common/StatusBadge';
import { SkeletonDetail } from '../components/loading/SkeletonDetail';
import { ArrowLeft, Network, CalendarClock, XCircle, RefreshCw } from 'lucide-react';
import { Button, ErrorBanner } from '../components/common';
import { PATHS } from '../routes/paths';

export const WorkflowDetailPage = () => {
  const { workflowId } = useParams<{ workflowId: string }>();
  const navigate = useNavigate();
  const [viewMode, setViewMode] = useState<'dag' | 'timeline'>('dag');
  const [selectedStepId, setSelectedStepId] = useState<number | null>(null);
  const { state: workflow, loading, error, isConnected, reconnect } = useWorkflowState(
    workflowId || null
  );
  const { cancelWorkflow, retryWorkflow } = useWorkflows();
  const workflowDenial = parsePermissionDenial(workflow?.error);

  const handleCancel = useCallback(async () => {
    if (!workflowId) return;
    try {
      await cancelWorkflow(workflowId);
    } catch {
      // error shown via Redux state
    }
  }, [workflowId, cancelWorkflow]);

  const handleRetry = useCallback(async () => {
    if (!workflowId) return;
    try {
      const newWorkflowId = await retryWorkflow(workflowId);
      if (newWorkflowId) {
        navigate(PATHS.WORKFLOW_DETAIL(newWorkflowId));
      }
    } catch {
      // error shown via Redux state
    }
  }, [workflowId, retryWorkflow, navigate]);

  if (loading) {
    return (
      <div className="space-y-6">
        <Breadcrumbs items={[{ label: 'Executions' }, { label: workflowId || 'Loading...' }]} />
        <SkeletonDetail />
      </div>
    );
  }

  if (error) {
    return (
      <div className="space-y-4">
        <ErrorBanner message={`Error loading workflow: ${error}`} />
        <Button variant="secondary" onClick={() => navigate(PATHS.APP)}>Back to Executions</Button>
      </div>
    );
  }

  if (!workflow) {
    return (
      <div className="text-center py-12">
        <p className="text-gray-500">Service not found</p>
        <Button variant="secondary" onClick={() => navigate(PATHS.APP)} className="mt-4">Back to Executions</Button>
      </div>
    );
  }

  const selectedStep = selectedStepId !== null ? workflow.steps?.[selectedStepId] : null;

  return (
    <div className="space-y-6">
      <Breadcrumbs items={[{ label: 'Executions', href: PATHS.APP }, { label: workflowId || 'Detail' }]} />

      {/* Header */}
      <div className="wf-app-card p-6">
        <div className="flex flex-col gap-4 xl:flex-row xl:items-start xl:justify-between">
          <div className="flex-1">
            <div className="flex items-center space-x-3">
              <button
                onClick={() => navigate(PATHS.APP)}
                className="text-slate-400 hover:text-slate-600 transition-colors"
              >
                <ArrowLeft size={20} />
              </button>
              <div>
                <h1 className="wf-text-title font-bold text-slate-900">Service Detail</h1>
                <p className="mt-1 break-all font-mono text-sm text-slate-500">{workflowId}</p>
              </div>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2 sm:gap-4">
            <div className="flex items-center space-x-2 rounded-full border border-slate-200 bg-slate-50 px-3 py-1.5">
              <div
                className={`h-2 w-2 rounded-full ${
                  isConnected ? 'bg-green-500 animate-pulse' : 'bg-red-500'
                }`}
              />
              <span className="text-sm font-medium text-slate-700">
                {isConnected ? 'Live' : 'Disconnected'}
              </span>
              {!isConnected && (
                <button
                  onClick={reconnect}
                  className="text-sm font-medium text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)]"
                >
                  Reconnect
                </button>
              )}
            </div>
            <StatusBadge status={workflow.status} />
            {(() => {
              const status = (workflow.status || '').toLowerCase();
              const canCancel = status === 'running';
              const canRetry = status === 'failed' || status === 'completed' || status === 'paused';
              return (
                <>
                  {canCancel && (
                    <Button variant="danger" icon={XCircle} onClick={handleCancel} className="px-3 py-1.5">Cancel</Button>
                  )}
                  {canRetry && (
                    <Button variant="secondary" icon={RefreshCw} onClick={handleRetry} className="px-3 py-1.5">Retry</Button>
                  )}
                </>
              );
            })()}
          </div>
        </div>
      </div>

      {/* Error Banner. A permission denial is surfaced the same way here as in
          the step inspector — the run-level view is often where a reader lands
          first, and pointing them at the fix matters more than consistency with
          how other failures render. */}
      {workflow.error &&
        (workflowDenial ? (
          <PermissionDeniedNotice denial={workflowDenial} />
        ) : (
          <ErrorBanner message={`Workflow Error: ${workflow.error}`} />
        ))}

      {/* Trace Viewer */}
      {workflow.traceId && (
        <div className="wf-app-card p-6">
          <TraceViewer traceId={workflow.traceId} />
        </div>
      )}

      {/* Current Step Info */}
      {workflow.currentStep && (
        <div className="wf-app-card p-6">
          <h3 className="text-base font-semibold text-slate-900">Current Step</h3>
          <div className="mt-2 text-sm text-slate-600">
            <p>{workflow.currentStep}</p>
          </div>
        </div>
      )}

      {/* DAG / Timeline Visualization */}
      <div className="wf-app-card p-6">
        <div className="flex items-center justify-between mb-4">
          <div>
            <h3 className="text-base font-semibold text-slate-900">
              Service Visualization
            </h3>
            <p className="mt-1 text-sm text-slate-500">
              {selectedStep
                ? (
                  <>
                    Inspecting{' '}
                    <span className="font-semibold text-[var(--wf-dag-selected-border)]">
                      {selectedStep.name || `Step ${selectedStep.stepId}`}
                    </span>
                    . Click another step to switch.
                  </>
                )
                : 'Click any step to inspect it and keep it highlighted.'}
            </p>
          </div>
          {/* View Mode Toggle */}
          <div className="flex items-center space-x-2 bg-slate-100 rounded-lg p-1">
            <button
              onClick={() => setViewMode('dag')}
              className={`flex items-center space-x-1.5 px-3 py-1.5 text-xs font-medium rounded-md transition-all ${
                viewMode === 'dag'
                  ? 'bg-white text-slate-900 shadow-sm'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              <Network size={14} />
              <span>DAG</span>
            </button>
            <button
              onClick={() => setViewMode('timeline')}
              className={`flex items-center space-x-1.5 px-3 py-1.5 text-xs font-medium rounded-md transition-all ${
                viewMode === 'timeline'
                  ? 'bg-white text-slate-900 shadow-sm'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              <CalendarClock size={14} />
              <span>Timeline</span>
            </button>
          </div>
        </div>
        {viewMode === 'dag'
          ? (
            <DAGViewer
              workflow={workflow}
              selectedStepId={selectedStepId}
              onStepClick={(stepId) => setSelectedStepId(stepId)}
            />
          )
          : (
            <TimelineViewer
              workflow={workflow}
              selectedStepId={selectedStepId}
              onStepClick={(stepId) => setSelectedStepId(stepId)}
            />
          )}
      </div>

      {/* Step Inspector */}
      {selectedStepId !== null && workflow.steps?.[selectedStepId] && (
        <div className="wf-app-card p-6">
          <StepInspector
            step={workflow.steps[selectedStepId]}
            workflowCtime={workflow.ctime}
            onClose={() => setSelectedStepId(null)}
          />
        </div>
      )}

      {/* State Inspector */}
      <div className="wf-app-card p-6">
        <StateInspector workflow={workflow} loading={loading} />
      </div>
    </div>
  );
};

export default WorkflowDetailPage;
