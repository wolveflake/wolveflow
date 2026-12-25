import { useState, useMemo, useEffect, useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { useConfigurations } from '../hooks/useConfigurations';
import { ViewDensityToggle } from '../components/common/ViewDensityToggle';
import { SkeletonCardList } from '../components/loading/SkeletonCard';
import { ConfigurationTable } from '../components/table/ConfigurationTable';
import { RefreshCw, Plus, Search, Settings } from 'lucide-react';
import { Button, EmptyState, ErrorBanner } from '../components/common';
import { PATHS } from '../routes/paths';

export const ConfigurationsPage = () => {
  const navigate = useNavigate();
  const { configurations, loading, error, fetchConfigurations, deleteConfiguration, clearError } = useConfigurations();

  useEffect(() => {
    fetchConfigurations();
  }, [fetchConfigurations]);

  const handleDelete = useCallback(async (configId: string) => {
    if (!confirm('Are you sure you want to delete this configuration?')) return;
    try {
      await deleteConfiguration(configId);
    } catch {
      // error is in Redux state
    }
  }, [deleteConfiguration]);

  const [searchQuery, setSearchQuery] = useState('');

  const filteredConfigurations = useMemo(() => {
    return configurations.filter((config) => {
      return (
        searchQuery === '' ||
        config.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        (config.id || '').toLowerCase().includes(searchQuery.toLowerCase()) ||
        (config.description || '').toLowerCase().includes(searchQuery.toLowerCase())
      );
    });
  }, [configurations, searchQuery]);

  if (loading && configurations.length === 0) {
    return (
      <div className="space-y-6">
        <div className="flex flex-col gap-3 sm:flex-row sm:justify-between sm:items-center">
          <div>
            <h1 className="wf-text-title font-bold text-slate-900">Services</h1>
            <p className="mt-1 max-w-2xl text-sm text-slate-500">A service connects your processors and APIs into a reusable automation. Compose it once, then run it manually, on a schedule, or in response to an external event via a trigger.</p>
          </div>
        </div>
        <SkeletonCardList count={5} />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:justify-between sm:items-center">
        <div>
          <h1 className="wf-text-title font-bold text-slate-900">Services</h1>
          <p className="mt-1 max-w-2xl text-sm text-slate-500">A service connects your processors and APIs into a reusable automation. Compose it once, then run it manually, on a schedule, or in response to an external event via a trigger.</p>
        </div>
        <div className="flex flex-shrink-0 items-center space-x-3 whitespace-nowrap">
          <ViewDensityToggle />
          <Button variant="secondary" icon={RefreshCw} onClick={() => fetchConfigurations()} title="Refresh" className="px-3" />
          <Button icon={Plus} onClick={() => navigate(PATHS.CONFIGURATIONS_NEW)}>New Service</Button>
        </div>
      </div>

      {error && <ErrorBanner message={error} onDismiss={clearError} />}

      {configurations.length === 0 ? (
        <EmptyState
          icon={Settings}
          title="No services yet"
          description="A service defines the steps, processors, and flow for each automation you run."
          actionLabel="Create Your First Service"
          actionIcon={Plus}
          onAction={() => navigate(PATHS.CONFIGURATIONS_NEW)}
        />
      ) : (
        <>
          <div className="flex items-center space-x-4">
            <div className="relative flex-1 max-w-md">
              <Search size={14} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                placeholder="Search services..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="w-full pl-9 pr-4 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
              />
            </div>
          </div>

          <ConfigurationTable configurations={filteredConfigurations} onDelete={handleDelete} />
        </>
      )}
    </div>
  );
};

export default ConfigurationsPage;
