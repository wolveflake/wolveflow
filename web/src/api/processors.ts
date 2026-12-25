import { apiClient } from './client';
import type { Processor } from '../types/processor';

export const processorsAPI = {
  // GET /v1/processors
  list: async (): Promise<{ processors: Processor[] }> => {
    return apiClient.get<{ processors: Processor[] }>('/processors');
  },

  // GET /v1/processors/{processor_id}
  get: async (processorId: string): Promise<{ processor: Processor }> => {
    return apiClient.get<{ processor: Processor }>(`/processors/${processorId}`);
  },

  // POST /v1/processors
  create: async (processor: Processor): Promise<{ processor: Processor }> => {
    return apiClient.post<{ processor: Processor }>('/processors', { processor });
  },

  // PUT /v1/processors/{processor_id}
  update: async (processor: Processor): Promise<{ processor: Processor }> => {
    return apiClient.put<{ processor: Processor }>(`/processors/${processor.id}`, { processor });
  },

  // DELETE /v1/processors/{processor_id}
  delete: async (processorId: string): Promise<{}> => {
    return apiClient.delete<{}>(`/processors/${processorId}`);
  },
};
