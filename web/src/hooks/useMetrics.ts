import { useState, useEffect, useCallback } from 'react';
import { metricsAPI } from '../api';
import type { MetricsDashboardData, TimeRange } from '../types';

interface UseMetricsOptions {
  autoRefreshInterval?: number;
  initialTimeRange?: TimeRange;
}

interface UseMetricsResult {
  data: MetricsDashboardData | null;
  loading: boolean;
  error: string | null;
  timeRange: TimeRange;
  setTimeRange: (range: TimeRange) => void;
  refresh: () => Promise<void>;
}

export const useMetrics = (options: UseMetricsOptions = {}): UseMetricsResult => {
  const { autoRefreshInterval, initialTimeRange = '7d' } = options;

  const [data, setData] = useState<MetricsDashboardData | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [timeRange, setTimeRange] = useState<TimeRange>(initialTimeRange);

  const fetchMetrics = useCallback(async () => {
    try {
      setError(null);
      const result = await metricsAPI.getDashboardMetrics(timeRange);
      setData(result);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to fetch metrics');
    } finally {
      setLoading(false);
    }
  }, [timeRange]);

  // Fetch on mount and when timeRange changes
  useEffect(() => {
    setLoading(true);
    fetchMetrics();
  }, [fetchMetrics]);

  // Set up auto-refresh if interval is provided
  useEffect(() => {
    if (autoRefreshInterval && autoRefreshInterval > 0) {
      const intervalId = setInterval(fetchMetrics, autoRefreshInterval);
      return () => clearInterval(intervalId);
    }
  }, [fetchMetrics, autoRefreshInterval]);

  return {
    data,
    loading,
    error,
    timeRange,
    setTimeRange,
    refresh: fetchMetrics,
  };
};
