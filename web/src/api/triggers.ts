import { apiClient } from './client';
import type { Trigger, TriggerRuntimeInfo, TriggerExecution } from '../types/trigger';

type RawEntrypointTemplate = {
  template?: Record<string, unknown>;
  staticData?: Record<string, unknown>;
  static_data?: Record<string, unknown>;
  mappings?: Record<string, string>;
};

type RawTrigger = Partial<Trigger> & {
  trigger_id?: string;
  workflow_cfg_id?: string;
  cron_config?: Trigger['cronConfig'];
  webhook_config?: Trigger['webhookConfig'];
  slack_config?: Trigger['slackConfig'];
  telegram_config?: Trigger['telegramConfig'];
  instagram_config?: Trigger['instagramConfig'];
  snapchat_config?: Trigger['snapchatConfig'];
  whatsapp_config?: Trigger['whatsappConfig'];
  entrypoint_template?: RawEntrypointTemplate;
  entrypointTemplate?: RawEntrypointTemplate;
};

function normalizeTrigger(raw: RawTrigger): Trigger {
  if (!raw || typeof raw !== 'object') return raw as Trigger;

  const entrypointTemplate = raw.entrypointTemplate || raw.entrypoint_template;
  return {
    ...raw,
    triggerId: raw.triggerId || raw.trigger_id,
    workflowCfgId: raw.workflowCfgId || raw.workflow_cfg_id,
    cronConfig: raw.cronConfig || raw.cron_config,
    webhookConfig: raw.webhookConfig || raw.webhook_config,
    slackConfig: raw.slackConfig || raw.slack_config,
    telegramConfig: raw.telegramConfig || raw.telegram_config,
    instagramConfig: raw.instagramConfig || raw.instagram_config,
    snapchatConfig: raw.snapchatConfig || raw.snapchat_config,
    whatsappConfig: raw.whatsappConfig || raw.whatsapp_config,
    entrypointTemplate: entrypointTemplate
      ? {
          template: entrypointTemplate.template || entrypointTemplate.staticData || entrypointTemplate.static_data || {},
          mappings: entrypointTemplate.mappings || {},
        }
      : undefined,
  } as Trigger;
}

function serializeTrigger(trigger: Partial<Trigger>): Record<string, unknown> {
  const { entrypointTemplate, ...rest } = trigger;
  const serialized: Record<string, unknown> = { ...rest };
  if (typeof serialized.workflowCfgId === 'string' && serialized.workflowCfgId.trim() === '') {
    delete serialized.workflowCfgId;
  }

  if (!entrypointTemplate) return serialized;

  return {
    ...serialized,
    entrypointTemplate: {
      staticData: entrypointTemplate.template || {},
    },
  };
}

export const triggersAPI = {
  // GET /v1/triggers[?workflow_cfg_id=...]
  list: async (opts?: { workflowCfgId?: string }): Promise<{ triggers: Trigger[] }> => {
    const query = opts?.workflowCfgId
      ? `?workflow_cfg_id=${encodeURIComponent(opts.workflowCfgId)}`
      : '';
    const response = await apiClient.get<{ triggers?: RawTrigger[] }>(`/triggers${query}`);
    return { triggers: (response.triggers || []).map(normalizeTrigger) };
  },

  // GET /v1/triggers/{trigger_id}
  get: async (triggerId: string): Promise<{ trigger: Trigger; runtimeInfo: TriggerRuntimeInfo }> => {
    const response = await apiClient.get<{ trigger: RawTrigger; runtimeInfo: TriggerRuntimeInfo }>(`/triggers/${triggerId}`);
    return { ...response, trigger: normalizeTrigger(response.trigger) };
  },

  // DELETE /v1/triggers/{trigger_id}
  delete: async (triggerId: string): Promise<Record<string, never>> => {
    return apiClient.delete<Record<string, never>>(`/triggers/${triggerId}`);
  },

  // POST /v1/triggers/{trigger_id}/enable
  enable: async (triggerId: string): Promise<{ trigger: Trigger }> => {
    return apiClient.post<{ trigger: Trigger }>(`/triggers/${triggerId}/enable`, {});
  },

  // POST /v1/triggers/{trigger_id}/disable
  disable: async (triggerId: string): Promise<{ trigger: Trigger }> => {
    return apiClient.post<{ trigger: Trigger }>(`/triggers/${triggerId}/disable`, {});
  },

  // GET /v1/triggers/{trigger_id}/executions
  listExecutions: async (triggerId: string): Promise<{ executions: TriggerExecution[] }> => {
    return apiClient.get<{ executions: TriggerExecution[] }>(`/triggers/${triggerId}/executions`);
  },

  // POST /v1/triggers
  create: async (trigger: Partial<Trigger>): Promise<{ trigger: Trigger }> => {
    const response = await apiClient.post<{ trigger: RawTrigger }>('/triggers', { trigger: serializeTrigger(trigger) });
    return { trigger: normalizeTrigger(response.trigger) };
  },

  // PUT /v1/triggers/{trigger_id}
  update: async (trigger: Partial<Trigger>): Promise<{ trigger: Trigger }> => {
    const response = await apiClient.put<{ trigger: RawTrigger }>(`/triggers/${trigger.triggerId}`, { trigger: serializeTrigger(trigger) });
    return { trigger: normalizeTrigger(response.trigger) };
  },

  // POST /v1/triggers/{trigger_id}/trigger
  manualTrigger: async (triggerId: string): Promise<{ workflowId: string }> => {
    return apiClient.post<{ workflowId: string }>(`/triggers/${triggerId}/trigger`, {});
  },
};
