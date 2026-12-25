export interface LambdaConfig {
  url: string;
  weight?: number;
}

export interface HttpProcessorConfig {
  lambdas: LambdaConfig[];
  max_retries?: number;
  max_execution_time_ms?: number;
}

export interface DelayedProcessorConfig {
  duration_ms: number;
}

export type ApprovalProcessorConfig = Record<string, never>;

export interface FieldSchemaConfig {
  type: string;
  required: boolean;
  description: string;
}

export interface ProcessorConfig {
  id?: string;
  http?: HttpProcessorConfig;
  delayed?: DelayedProcessorConfig;
  approval?: ApprovalProcessorConfig;
  integration?: {
    integration: string;
    operation: string;
    max_retries?: number;
    max_execution_time_ms?: number;
  };
  input_schema?: Record<string, FieldSchemaConfig>;
  output_schema?: Record<string, FieldSchemaConfig>;
  documentation?: string;
  configuration?: Record<string, FieldSchemaConfig>;
  configuration_values?: Record<string, unknown>;
}

export interface BranchConfig {
  name: string;
  description?: string;
}

export interface StepDependencyConfig {
  step_id: number;
  branches?: string[];
}

export interface StepConfig {
  id: number;
  name: string;
  inputs?: number[];
  processor_id?: string;
  processor?: ProcessorConfig;
  workflow_cfg_id?: string;
  workflow_cfg?: WorkflowConfiguration;
  input_mappings?: Record<string, string>;
  dependencies?: StepDependencyConfig[];
  branches?: BranchConfig[];
}

export const stepInputIds = (step: StepConfig): number[] =>
  step.dependencies?.length
    ? step.dependencies.map((dependency) => dependency.step_id)
    : step.inputs || [];

export interface WorkflowConfiguration {
  id?: string;
  name: string;
  description?: string;
  steps: StepConfig[];
  result_step_ids?: number[];
  is_durable?: boolean;
  /**
   * The team that owns this service, and so the caller identity every
   * permission check uses. Left unset the backend fills it in — the default
   * team when the author is on none, their only team when they are on one. It
   * must be supplied only when the author belongs to two or more teams, where
   * guessing would silently decide which processors the service can call.
   */
  team?: string;
}

export interface ConfigurationsState {
  configurations: WorkflowConfiguration[];
  currentConfiguration: WorkflowConfiguration | null;
  loading: boolean;
  error: string | null;
}
