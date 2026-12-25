import { apiClient } from './client';
import type { SecretInfo, K8sSecretRef } from '../types/trigger';

export const secretsAPI = {
  list: async (): Promise<{ secrets: SecretInfo[] }> => {
    return apiClient.get<{ secrets: SecretInfo[] }>('/secrets');
  },

  create: async (req: { name: string; key: string; value: string }): Promise<{ ref: K8sSecretRef }> => {
    return apiClient.post<{ ref: K8sSecretRef }>('/secrets/upsert', req);
  },

  delete: async (name: string): Promise<{}> => {
    return apiClient.delete<{}>(`/secrets/${name}`);
  },

  deleteKey: async (name: string, key: string): Promise<{}> => {
    return apiClient.delete<{}>(`/secrets/${name}/keys/${key}`);
  },

  // Update a secret key's value (uses the same upsert endpoint)
  updateKey: async (req: { name: string; key: string; value: string }): Promise<{ ref: K8sSecretRef }> => {
    return apiClient.post<{ ref: K8sSecretRef }>('/secrets/upsert', req);
  },
};
