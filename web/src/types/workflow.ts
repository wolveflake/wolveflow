// Workflow types
export interface TriggerWorkflowRequest {
  // Either workflow_cfg_id (reference existing config) or workflow_cfg (inline config)
  workflow_cfg_id?: string;
  workflow_cfg?: WorkflowConfig;
  entrypoint: Record<string, any>;
}

export interface TriggerWorkflowResponse {
  workflowId: string;  // camelCase to match protobuf JSON serialization
}

export interface WorkflowConfig {
  id?: string;
  name: string;
  description?: string;
  steps: WorkflowStep[];
  is_durable?: boolean;
}

export interface Lambda {
  url: string;
}

export interface HttpProcessor {
  lambdas: Lambda[];
}

export interface Processor {
  http?: HttpProcessor;
}

export interface WorkflowStep {
  id: number;
  name: string;
  inputs?: number[];
  dependencies?: Array<{
    step_id: number;
    branches?: string[];
  }>;
  branches?: Array<{ name: string; description?: string }>;
  processor?: Processor;
  config?: Record<string, any>;
}

export interface StepInfo {
  stepId: number;
  status: string;
  mtime: number;
  eventId?: string;
  workflowId?: string; // sub-workflow ID if this step triggered one
  // Fields added by SSE enrichment
  name?: string;
  color?: string;
  inputs?: number[];
  // Resolved event payloads: this step's output, and its input payloads (from dependency steps)
  outputPayload?: any;
  inputPayloads?: Record<string, any>;
}

export interface WorkflowState {
  workflowId: string;
  status: string;
  currentStep?: string;
  steps?: Record<number, StepInfo>;
  workflowCfgId?: string;
  parentWorkflowId?: string;
  userId?: string;
  orgId?: string;
  ctime: number;
  mtime: number;
  error?: string;
  traceId?: string;
}

export interface WorkflowsState {
  workflows: WorkflowState[];
  currentWorkflow: WorkflowState | null;
  loading: boolean;
  loadingMore: boolean;
  error: string | null;
  nextPageToken: string;
}
