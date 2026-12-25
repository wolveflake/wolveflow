export interface CronTriggerConfig {
  cronExpression: string;
  timezone: string;
}

export interface WebhookTriggerConfig {
  webhookType: string;
  secret?: SecretValue;
  eventTypes: string[];
  filterExpression: string;
  urlPath: string;
}

export interface K8sSecretRef {
  name: string;
  key: string;
}

export interface SecretInfo {
  name: string;
  keys: string[];
  labels: Record<string, string>;
}

export interface SecretValue {
  text?: string;
  k8sSecretRef?: K8sSecretRef;
}

export interface SlackTriggerConfig {
  signingSecret: SecretValue;
  eventTypes: string[];
  channelIds: string[];
  botUserId: string;
  urlPath: string;
}

export interface TelegramTriggerConfig {
  secretToken?: SecretValue;
  eventTypes: string[];
  botUserId: string;
  urlPath: string;
}

export interface InstagramTriggerConfig {
  appSecret?: SecretValue;
  eventTypes: string[];
  verifyToken: string;
  urlPath: string;
}

export interface SnapchatTriggerConfig {
  signingSecret?: SecretValue;
  eventTypes: string[];
  snapAppId: string;
  urlPath: string;
}

export interface WhatsAppTriggerConfig {
  appSecret?: SecretValue;
  eventTypes: string[];
  verifyToken: string;
  urlPath: string;
}

export interface EntrypointTemplate {
  template: Record<string, any>;
  mappings: Record<string, string>;
}

export interface Trigger {
  triggerId: string;
  name: string;
  description: string;
  type: string;
  status: string;
  cronConfig?: CronTriggerConfig;
  webhookConfig?: WebhookTriggerConfig;
  slackConfig?: SlackTriggerConfig;
  telegramConfig?: TelegramTriggerConfig;
  instagramConfig?: InstagramTriggerConfig;
  snapchatConfig?: SnapchatTriggerConfig;
  whatsappConfig?: WhatsAppTriggerConfig;
  workflowCfgId?: string;
  entrypointTemplate?: EntrypointTemplate;
  ctime: number;
  mtime: number;
  owner: string;
  tags: string[];
}

export interface TriggerRuntimeInfo {
  cron?: { nextFireTime: number; lastFireTime: number };
  webhook?: { webhookUrl: string };
  slack?: { webhookUrl: string };
}

export interface TriggerExecution {
  executionId: string;
  triggerId: string;
  workflowId: string;
  status: string;
  errorMessage: string;
  triggerPayload: Record<string, any>;
  entrypoint: Record<string, any>;
  executionTime: number;
  durationMs: number;
}

export interface TriggersState {
  triggers: Trigger[];
  currentTrigger: Trigger | null;
  runtimeInfo: TriggerRuntimeInfo | null;
  executions: TriggerExecution[];
  loading: boolean;
  error: string | null;
}
