import { apiClient } from './client';

export interface ResourceUsage {
  remaining: number;
  maxTokens: number;
  refillPerSecond: number;
}

export interface QuotaUsage {
  maxCount: number;
}

export interface GetUsageResponse {
  resources: Record<string, ResourceUsage>;
  quotas: Record<string, QuotaUsage>;
}

export const ratelimitAPI = {
  getUsage: async (orgId: string): Promise<GetUsageResponse> => {
    return apiClient.get<GetUsageResponse>(`/ratelimit/usage/${orgId}`);
  },
};
