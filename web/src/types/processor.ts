import type { SecretValue } from './trigger';

export interface FieldSchema {
  type: string;
  required: boolean;
  description: string;
}

export interface Lambda {
  url: string;
  weight: number;
}

export interface HttpProcessor {
  lambdas: Lambda[];
  maxRetries: number;
  maxExecutionTimeMs: number;
}

export interface DelayedProcessor {
  durationMs: number;
}

export type ApprovalProcessor = Record<string, never>;

export interface IntegrationProcessor {
  // Registry key: "dropbox", "instagram_poster", etc.
  integration: string;
  // Operation within the integration (e.g. "list_folder_with_links").
  operation: string;
  maxRetries?: number;
  maxExecutionTimeMs?: number;
}

export interface Processor {
  id: string;
  /**
   * The capability namespace this processor belongs to — "payments",
   * "identity". Empty means the default domain.
   *
   * A domain is just a folder until two teams own domains. From then on the
   * domain's owning team is what decides which services may call this
   * processor without a grant.
   */
  domain?: string;
  http?: HttpProcessor;
  delayed?: DelayedProcessor;
  approval?: ApprovalProcessor;
  integration?: IntegrationProcessor;
  inputSchema?: Record<string, FieldSchema>;
  outputSchema?: Record<string, FieldSchema>;
  documentation?: string;
  configuration?: Record<string, FieldSchema>;
  configurationValues?: Record<string, unknown>;
  secretConfigurationValues?: Record<string, SecretValue>;
}

export interface ProcessorsState {
  processors: Processor[];
  currentProcessor: Processor | null;
  loading: boolean;
  error: string | null;
}
