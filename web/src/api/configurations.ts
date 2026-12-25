import { apiClient } from './client';
import type { WorkflowConfiguration, StepConfig } from '../types/configuration';

// Normalize a step from gRPC-gateway camelCase to the snake_case the UI expects.
function normalizeStep(raw: any): StepConfig {
  return {
    id: raw.id,
    name: raw.name,
    inputs: raw.inputs || [],
    processor_id: raw.processor_id || raw.processorId,
    processor: raw.processor,
    workflow_cfg_id: raw.workflow_cfg_id || raw.workflowCfgId,
    workflow_cfg: raw.workflow_cfg || raw.workflowCfg
      ? normalizeWorkflowConfig(raw.workflow_cfg || raw.workflowCfg)
      : undefined,
    input_mappings: raw.input_mappings || raw.inputMappings,
    dependencies: raw.dependencies?.length ? raw.dependencies.map((dependency: {
      step_id?: number;
      stepId?: number;
      branches?: string[];
    }) => ({
      step_id: dependency.step_id ?? dependency.stepId ?? 0,
      branches: dependency.branches || [],
    })) : undefined,
    branches: (raw.branches || []).map((branch: { name?: string; description?: string }) => ({
      name: branch.name || '',
      description: branch.description,
    })),
  };
}

// Normalize a workflow config from gRPC-gateway camelCase to snake_case.
function normalizeWorkflowConfig(raw: any): WorkflowConfiguration {
  return {
    id: raw.id,
    name: raw.name,
    description: raw.description,
    steps: (raw.steps || []).map(normalizeStep),
    result_step_ids: raw.result_step_ids || raw.resultStepIds,
    is_durable: raw.is_durable ?? raw.isDurable,
  };
}

export const configurationsAPI = {
  // GET /v1/configs — returns full config with workflows and processors
  list: async (): Promise<{ config: { workflows: WorkflowConfiguration[]; processors: any[] } }> => {
    const response = await apiClient.get<any>('/configs');
    const workflows = (response.config?.workflows || []).map(normalizeWorkflowConfig);
    return { config: { workflows, processors: response.config?.processors || [] } };
  },

  // GET /v1/configs/workflow/{workflow_cfg_id}
  get: async (workflowCfgId: string): Promise<{ workflow_cfg: WorkflowConfiguration }> => {
    const response = await apiClient.get<any>(`/configs/workflow/${workflowCfgId}`);
    const raw = response.workflow_cfg || response.workflowCfg;
    return { workflow_cfg: normalizeWorkflowConfig(raw) };
  },

  // POST /v1/configs/workflow — create or update
  save: async (workflowCfg: WorkflowConfiguration): Promise<{}> => {
    return apiClient.post<{}>('/configs/workflow', { workflow_cfg: workflowCfg });
  },

  // DELETE /v1/configs/workflow/{workflow_cfg_id}
  delete: async (workflowCfgId: string): Promise<{}> => {
    return apiClient.delete<{}>(`/configs/workflow/${workflowCfgId}`);
  },
};
