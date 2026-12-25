import { apiClient } from './client';
import type { MetricsDashboardData, TimeRange } from '../types';

export const metricsAPI = {
  getDashboardMetrics: async (range: TimeRange = '7d'): Promise<MetricsDashboardData> => {
    return apiClient.get<MetricsDashboardData>(`/metrics/dashboard?range=${encodeURIComponent(range)}`);
  },
};
