import { useState } from 'react';
import { PATHS } from '../../routes/paths';
import { useNavigate } from 'react-router-dom';
import { Layers, ChevronDown, ChevronUp } from 'lucide-react';
import { WorkPoolForm } from './WorkPoolForm';
import { useWorkflows } from '../../hooks';
import { createWorkPoolTriggerRequest, type WorkPoolConfig } from '../../utils/workPoolUtils';
import type { TriggerWorkflowResponse } from '../../types';

export const WorkPoolSection = () => {
  const navigate = useNavigate();
  const { triggerWorkflow, loading, error } = useWorkflows();
  const [isExpanded, setIsExpanded] = useState(false);
  const [triggeredWorkflowId, setTriggeredWorkflowId] = useState<string | null>(null);

  const handleSubmit = async (config: WorkPoolConfig) => {
    try {
      const request = createWorkPoolTriggerRequest(config);
      const result = (await triggerWorkflow(request)) as TriggerWorkflowResponse;

      setTriggeredWorkflowId(result.workflowId);

      // Auto-navigate to workflow detail page after 2 seconds
      setTimeout(() => {
        navigate(PATHS.WORKFLOW_DETAIL(result.workflowId));
      }, 2000);
    } catch (err) {
      console.error('Failed to trigger work pool:', err);
    }
  };

  return (
    <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
      <button
        type="button"
        onClick={() => setIsExpanded(!isExpanded)}
        className="w-full px-4 py-3 flex items-center justify-between hover:bg-slate-50 transition-colors duration-200"
      >
        <div className="flex items-center space-x-3">
          <div className="w-8 h-8 bg-gradient-to-br from-[var(--wf-primary-soft-bg)] to-[var(--wf-primary-soft-bg)] rounded-lg flex items-center justify-center">
            <Layers size={16} className="text-[var(--wf-accent)]" />
          </div>
          <div className="text-left">
            <h3 className="text-sm font-semibold text-slate-900">Work Pool</h3>
            <p className="text-xs text-slate-500">Distribute work across parallel shards for faster processing</p>
          </div>
        </div>
        {isExpanded ? (
          <ChevronUp size={18} className="text-slate-400" />
        ) : (
          <ChevronDown size={18} className="text-slate-400" />
        )}
      </button>

      {isExpanded && (
        <div className="px-4 pb-4 border-t border-slate-100">
          <div className="pt-4">
            {triggeredWorkflowId ? (
              <div className="bg-green-50 border border-green-200 rounded-md p-4">
                <div className="flex">
                  <div className="flex-shrink-0">
                    <svg
                      className="h-4 w-4 text-green-500"
                      viewBox="0 0 20 20"
                      fill="currentColor"
                    >
                      <path
                        fillRule="evenodd"
                        d="M10 18a8 8 0 100-16 8 8 0 000 16zm3.707-9.293a1 1 0 00-1.414-1.414L9 10.586 7.707 9.293a1 1 0 00-1.414 1.414l2 2a1 1 0 001.414 0l4-4z"
                        clipRule="evenodd"
                      />
                    </svg>
                  </div>
                  <div className="ml-3">
                    <h3 className="text-xs font-semibold text-green-800">
                      Work pool triggered successfully!
                    </h3>
                    <div className="mt-1 text-xs text-green-700">
                      <p>Workflow ID: {triggeredWorkflowId}</p>
                      <p className="mt-1">Redirecting to service detail page...</p>
                    </div>
                  </div>
                </div>
              </div>
            ) : (
              <>
                <WorkPoolForm onSubmit={handleSubmit} loading={loading} />
                {error && (
                  <div className="mt-4 bg-red-50 border border-red-200 rounded-md p-3">
                    <div className="flex">
                      <div className="flex-shrink-0">
                        <svg className="h-4 w-4 text-red-500" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M12 8v4m0 4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
                        </svg>
                      </div>
                      <div className="ml-3">
                        <h3 className="text-xs font-semibold text-red-800">{error}</h3>
                      </div>
                    </div>
                  </div>
                )}
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
};

export default WorkPoolSection;
