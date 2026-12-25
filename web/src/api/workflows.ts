import { apiClient } from './client';
import type { TriggerWorkflowRequest, TriggerWorkflowResponse, WorkflowState } from '../types';

// Maps protobuf WorkflowState status enums to UI status strings
// gRPC-gateway may send enums as strings or numeric values
function normalizeStatus(status: string | number): string {
  switch (String(status)) {
    case 'PENDING': case '0': return 'pending';
    case 'IN_PROGRESS': case '1': return 'running';
    case 'STUCK_EXECUTION': case '2': return 'failed';
    case 'COMPLETED': case '3': return 'completed';
    case 'PAUSED': case '4': return 'paused';
    case 'FAILED': case '5': return 'failed';
    default: return String(status)?.toLowerCase() || 'unknown';
  }
}

// Normalize a raw workflow state from gRPC-gateway JSON
function normalizeWorkflow(raw: any): WorkflowState {
  let currentStep: string | undefined;
  if (raw.steps) {
    let latestMtime = 0;
    for (const [stepIdStr, stepState] of Object.entries<any>(raw.steps)) {
      const stepId = Number(stepIdStr);
      const stepMtime = Number(stepState.mtime || 0);
      if (stepMtime > latestMtime && stepId > 0) {
        latestMtime = stepMtime;
        currentStep = stepId === 0 ? 'Entry' : `Step ${stepId}`;
      }
    }
  }

  return {
    workflowId: raw.workflowId || '',
    status: normalizeStatus(raw.status || ''),
    currentStep,
    steps: raw.steps,
    workflowCfgId: raw.workflowCfgId,
    parentWorkflowId: raw.parentWorkflowId,
    userId: raw.userId,
    orgId: raw.orgId,
    ctime: Number(raw.ctime || 0),
    mtime: Number(raw.mtime || 0),
  };
}

export const workflowsAPI = {
  // GET /v1/workflows
  list: async (pageSize?: number, pageToken?: string): Promise<{
    workflows: WorkflowState[];
    nextPageToken: string;
  }> => {
    const params = new URLSearchParams();
    if (pageSize) params.set('page_size', String(pageSize));
    if (pageToken) params.set('page_token', pageToken);
    const query = params.toString();
    const endpoint = query ? `/workflows?${query}` : '/workflows';
    const response = await apiClient.get<{ workflows: any[]; nextPageToken?: string }>(endpoint);
    return {
      workflows: (response.workflows || []).map(normalizeWorkflow),
      nextPageToken: response.nextPageToken || '',
    };
  },

  // POST /v1/workflows/trigger
  trigger: async (request: TriggerWorkflowRequest): Promise<TriggerWorkflowResponse> => {
    return apiClient.post<TriggerWorkflowResponse>('/workflows/trigger', request);
  },

  // GET /v1/workflow/state/{workflow_id}
  getState: async (workflowId: string): Promise<WorkflowState> => {
    const raw = await apiClient.get<any>(`/workflow/state/${workflowId}`);
    return normalizeWorkflow(raw.workflowState || raw);
  },

  // POST /v1/workflows/{workflow_id}/cancel
  cancel: async (workflowId: string, reason?: string): Promise<{ workflowState: WorkflowState }> => {
    const response = await apiClient.post<any>(`/workflows/${workflowId}/cancel`, { reason });
    return { workflowState: normalizeWorkflow(response.workflowState || response) };
  },

  // POST /v1/workflows/{workflow_id}/retry
  retry: async (workflowId: string): Promise<{ workflowId: string }> => {
    return apiClient.post<{ workflowId: string }>(`/workflows/${workflowId}/retry`, {});
  },

  // GET /v1/events/{event_id}
  // Returns the full model.Event object. The actual payload is in the "event" field
  // (google.protobuf.Struct), but we return the whole object so the caller can
  // pick what to display.
  getEvent: async (eventId: string): Promise<any> => {
    const response = await apiClient.get<any>(`/events/${eventId}`);
    return response.event || response;
  },

  // SSE endpoint: /v1/workflow/state/{workflow_id}/stream
  // (handled by SSEClient in useWorkflowState hook)
};
