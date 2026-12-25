import type { WorkflowConfig, WorkflowStep, TriggerWorkflowRequest } from '../types';

export interface WorkPoolConfig {
  numberOfShards: number;
  taskUrl: string;
  jobParams: Record<string, any>;
}

export interface WorkPoolValidationResult {
  valid: boolean;
  errors: string[];
}

/**
 * Validates the work pool configuration
 */
export function validateWorkPoolConfig(config: WorkPoolConfig): WorkPoolValidationResult {
  const errors: string[] = [];

  // Validate number of shards
  if (!Number.isInteger(config.numberOfShards)) {
    errors.push('Number of shards must be an integer');
  } else if (config.numberOfShards < 1) {
    errors.push('Number of shards must be at least 1');
  } else if (config.numberOfShards > 1000) {
    errors.push('Number of shards cannot exceed 1000');
  }

  // Validate Task URL
  if (!config.taskUrl || config.taskUrl.trim() === '') {
    errors.push('Task URL is required');
  } else {
    try {
      new URL(config.taskUrl);
    } catch {
      errors.push('Task URL must be a valid URL');
    }
  }

  // Validate job params (must be a valid object)
  if (config.jobParams === null || typeof config.jobParams !== 'object' || Array.isArray(config.jobParams)) {
    errors.push('Job parameters must be a valid JSON object');
  }

  return {
    valid: errors.length === 0,
    errors,
  };
}

/**
 * Generates workflow config with N parallel shard steps
 */
export function generateWorkPoolWorkflowConfig(config: WorkPoolConfig): WorkflowConfig {
  const timestamp = Date.now();
  const steps: WorkflowStep[] = [];

  // Create N parallel shard steps, all with inputs: [0] (entry step)
  for (let i = 0; i < config.numberOfShards; i++) {
    steps.push({
      id: i + 1,
      name: `shard_${i}`,
      inputs: [0],
      processor: {
        http: {
          lambdas: [{ url: config.taskUrl }],
        },
      },
    });
  }

  return {
    name: `work_pool_${timestamp}`,
    description: `Work pool with ${config.numberOfShards} parallel shards`,
    steps,
  };
}

/**
 * Creates the full trigger request for a work pool
 */
export function createWorkPoolTriggerRequest(config: WorkPoolConfig): TriggerWorkflowRequest {
  const workflowConfig = generateWorkPoolWorkflowConfig(config);

  return {
    workflow_cfg: workflowConfig,
    entrypoint: {
      job_params: config.jobParams,
      total_shards: config.numberOfShards,
    },
  };
}

/**
 * Parses JSON string safely, returning null if invalid
 */
export function parseJobParams(jsonString: string): Record<string, any> | null {
  try {
    const parsed = JSON.parse(jsonString);
    if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null;
    }
    return parsed;
  } catch {
    return null;
  }
}
