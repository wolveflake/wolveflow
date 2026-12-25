import { useState, useEffect, useCallback } from 'react';
import { getOrgId, ratelimitAPI } from '../api';
import type { GetUsageResponse } from '../api';

interface UseRatelimitUsageResult {
  data: GetUsageResponse | null;
  loading: boolean;
  error: string | null;
  refresh: () => Promise<void>;
}

export const useRatelimitUsage = (): UseRatelimitUsageResult => {
  const [data, setData] = useState<GetUsageResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const fetchUsage = useCallback(async () => {
    try {
      setError(null);
      // getOrgId is null unless the hosted app's token provider set it.
      const orgId = getOrgId() || 'dev-org';
      const result = await ratelimitAPI.getUsage(orgId);
      setData(result);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to fetch rate limit usage');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchUsage();
    const intervalId = setInterval(fetchUsage, 30000);
    return () => clearInterval(intervalId);
  }, [fetchUsage]);

  return { data, loading, error, refresh: fetchUsage };
};
