// Streaming client for grpc-gateway server-streaming endpoints (NDJSON)

import { getOrgId } from './client';
import type { WorkflowState, StepInfo } from '../types';

// Maps protobuf WorkflowState status enums to UI status strings
// Handles proto enum strings, numeric values, and pre-converted lowercase strings
function convertWorkflowStatus(status: string | number): string {
  switch (String(status)) {
    case 'PENDING': case '0': case 'pending': return 'pending';
    case 'IN_PROGRESS': case '1': case 'running': return 'running';
    case 'STUCK_EXECUTION': case '2': case 'failed': return 'failed';
    case 'COMPLETED': case '3': case 'completed': return 'completed';
    case 'PAUSED': case '4': case 'paused': return 'paused';
    case 'FAILED': case '5': return 'failed';
    default: return 'unknown';
  }
}

// Maps protobuf StepState status enums to UI status strings
// gRPC-gateway may send enums as strings or numeric values
function convertStepStatus(status: string | number): string {
  switch (String(status)) {
    case 'PENDING_INPUTS': case '0': return 'pending';
    case 'EVENT_IN_PROGRESS': case '1': return 'running';
    case 'WORKFLOW_IN_PROGRESS': case '2': return 'running';
    case 'COMPLETED': case '3': return 'completed';
    case 'FAILED': case '4': return 'failed';
    case 'SKIPPED': case '5': return 'skipped';
    default: return 'pending';
  }
}

// Returns a color code for a given step status
function getColorForStatus(status: string): string {
  switch (status) {
    case 'pending': return '#9CA3AF';
    case 'running': return '#3B82F6';
    case 'completed': return '#10B981';
    case 'failed': return '#EF4444';
    case 'paused': return '#F59E0B';
    case 'skipped': return '#A78BFA';
    default: return '#6B7280';
  }
}

// Transforms raw workflow state into the enriched format the UI expects.
// Handles both gRPC-gateway format (camelCase, proto enum strings) and
// Go SSE handler format (snake_case, pre-converted status strings).
function transformWorkflowState(raw: any): WorkflowState {
  const steps: Record<number, StepInfo> = {};
  let currentStep: string | undefined;
  let latestMtime = 0;

  // Handle both camelCase (gRPC-gateway) and snake_case (Go SSE handler)
  const rawWorkflowId = raw.workflowId || raw.workflow_id || '';
  const rawCurrentStep = raw.currentStep || raw.current_step;
  const rawStatus = raw.status ?? '';

  // convertWorkflowStatus handles both proto enums and pre-converted strings
  const workflowStatus = convertWorkflowStatus(rawStatus);

  if (raw.steps) {
    for (const [stepIdStr, stepState] of Object.entries<any>(raw.steps)) {
      const stepId = Number(stepIdStr);

      // Go SSE handler sends pre-enriched steps with name, color, status already converted
      const isEnriched = stepState.name !== undefined && stepState.color !== undefined;

      let status: string;
      let name: string;
      let color: string;

      if (isEnriched) {
        // Pre-enriched from Go SSE handler — use as-is
        status = stepState.status;
        name = stepState.name;
        color = stepState.color;
      } else {
        // Raw proto from gRPC-gateway — convert
        status = convertStepStatus(stepState.status ?? '');
        name = stepId === 0 ? 'Entry' : `Step ${stepId}`;

        // When workflow is paused, show running steps as paused
        if (workflowStatus === 'paused' && status === 'running') {
          status = 'paused';
        }
        color = getColorForStatus(status);
      }

      steps[stepId] = {
        stepId,
        name,
        status,
        color,
        mtime: Number(stepState.mtime || 0),
        eventId: stepState.eventId || stepState.event_id,
        workflowId: stepState.workflowId || stepState.workflow_id,
        inputs: stepState.inputs || [],
      };

      const stepMtime = Number(stepState.mtime || 0);
      if (stepMtime > latestMtime && stepId > 0) {
        latestMtime = stepMtime;
        currentStep = name;
      }
    }
  }

  return {
    workflowId: rawWorkflowId,
    status: workflowStatus,
    currentStep: rawCurrentStep || currentStep,
    steps,
    workflowCfgId: raw.workflowCfgId || raw.workflow_cfg_id,
    parentWorkflowId: raw.parentWorkflowId || raw.parent_workflow_id,
    ctime: Number(raw.ctime || 0),
    mtime: Number(raw.mtime || 0),
    traceId: raw.traceId || raw.trace_id,
  };
}

export class SSEClient {
  private abortController: AbortController | null = null;
  private getToken: () => Promise<string | null>;

  constructor(getToken: () => Promise<string | null>) {
    this.getToken = getToken;
  }

  async connect(url: string, onMessage: (data: any) => void, onError?: (error: Event) => void) {
    // Close existing connection if any
    this.disconnect();

    const controller = new AbortController();
    this.abortController = controller;

    try {
      const token = await this.getToken();
      const orgId = getOrgId();
      const headers: Record<string, string> = {};
      if (token) {
        headers['Authorization'] = `Bearer ${token}`;
      }
      if (orgId) {
        headers['wolveflow-x-org-id'] = orgId;
      }

      const response = await fetch(url, {
        headers,
        signal: controller.signal,
      });

      if (!response.ok || !response.body) {
        throw new Error(`Stream request failed: ${response.status}`);
      }

      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;

        buffer += decoder.decode(value, { stream: true });

        // grpc-gateway streams NDJSON: one JSON object per line
        const lines = buffer.split('\n');
        buffer = lines.pop() || '';

        for (const line of lines) {
          let trimmed = line.trim();
          if (!trimmed) continue;
          // Handle SSE format: strip "data: " prefix
          if (trimmed.startsWith('data: ')) {
            trimmed = trimmed.slice(6);
          } else if (trimmed.startsWith('data:')) {
            trimmed = trimmed.slice(5);
          }
          if (!trimmed) continue;
          try {
            const parsed = JSON.parse(trimmed);
            // grpc-gateway wraps streaming responses in {"result": ...}
            const payload = parsed.result || parsed;
            const rawState = payload.workflowState || payload;
            onMessage(transformWorkflowState(rawState));
          } catch (error) {
            console.error('Failed to parse stream message:', error);
          }
        }
      }
    } catch (error: any) {
      if (error.name === 'AbortError') return;
      console.error('Stream connection error:', error);
      if (onError) {
        onError(error);
      }
    }
  }

  disconnect() {
    if (this.abortController) {
      this.abortController.abort();
      this.abortController = null;
    }
  }

  isConnected(): boolean {
    return this.abortController !== null;
  }
}
