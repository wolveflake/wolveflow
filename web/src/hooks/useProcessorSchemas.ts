import { useState, useEffect, useRef } from 'react';
import { processorsAPI } from '../api/processors';
import type { Processor } from '../types/processor';

/**
 * Fetches and caches processor details for a set of processor IDs.
 * Returns a map from processor ID to Processor (with schemas).
 */
export const useProcessorSchemas = (ids: string[]) => {
  const [processors, setProcessors] = useState<Record<string, Processor>>({});
  const [loading, setLoading] = useState(false);
  const cache = useRef<Record<string, Processor>>({});

  useEffect(() => {
    if (ids.length === 0) return;

    const uncached = ids.filter((id) => id && !cache.current[id]);
    if (uncached.length === 0) {
      // All already cached
      const result: Record<string, Processor> = {};
      for (const id of ids) {
        if (cache.current[id]) result[id] = cache.current[id];
      }
      setProcessors(result);
      return;
    }

    let cancelled = false;
    setLoading(true);

    Promise.all(
      uncached.map((id) =>
        processorsAPI
          .get(id)
          .then((res) => res.processor)
          .catch(() => null)
      )
    ).then((results) => {
      if (cancelled) return;
      for (const proc of results) {
        if (proc) cache.current[proc.id] = proc;
      }
      const result: Record<string, Processor> = {};
      for (const id of ids) {
        if (cache.current[id]) result[id] = cache.current[id];
      }
      setProcessors(result);
      setLoading(false);
    });

    return () => {
      cancelled = true;
    };
  }, [ids.join(',')]); // eslint-disable-line react-hooks/exhaustive-deps

  return { processors, loading };
};
