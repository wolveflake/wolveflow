import { useState, useMemo, useEffect, useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { useWorkflows } from '../hooks';
import { useConfigurations } from '../hooks/useConfigurations';
import { ViewDensityToggle } from '../components/common/ViewDensityToggle';
import { SkeletonCardList } from '../components/loading/SkeletonCard';
import { WorkflowTable } from '../components/table/WorkflowTable';
import { FilterBar } from '../components/filters/FilterBar';
import { Zap, RefreshCw, Workflow, Settings } from 'lucide-react';
import { Button, EmptyState, ErrorBanner } from '../components/common';
import { FirstRunOnboarding } from '../components/onboarding/FirstRunOnboarding';
import { PATHS } from '../routes/paths';

export const DashboardPage = () => {
  const navigate = useNavigate();
  const [initialFetchComplete, setInitialFetchComplete] = useState(false);
  const { workflows, loading, loadingMore, hasMore, error, fetchWorkflows, cancelWorkflow, retryWorkflow, loadMore, clearError } = useWorkflows();
  const {
    configurations,
    loading: configurationsLoading,
    error: configurationsError,
    fetchConfigurations,
    clearError: clearConfigurationsError,
  } = useConfigurations();

  // Fetch workflows and configurations from backend on mount
  useEffect(() => {
    let cancelled = false;

    Promise.all([fetchWorkflows(), fetchConfigurations()]).finally(() => {
      if (!cancelled) {
        setInitialFetchComplete(true);
      }
    });

    return () => {
      cancelled = true;
    };
  }, [fetchWorkflows, fetchConfigurations]);

  // Build a lookup map from config ID to name/description
  const configMap = useMemo(() => {
    const map: Record<string, { name: string; description?: string }> = {};
    for (const cfg of configurations) {
      if (cfg.id) {
        map[cfg.id] = { name: cfg.name, description: cfg.description };
      }
    }
    return map;
  }, [configurations]);

  const handleCancel = useCallback(async (workflowId: string) => {
    try {
      await cancelWorkflow(workflowId);
    } catch {
      // error is stored in Redux state and shown via ErrorBanner
    }
  }, [cancelWorkflow]);

  const handleRetry = useCallback(async (workflowId: string) => {
    try {
      const newWorkflowId = await retryWorkflow(workflowId);
      if (newWorkflowId) {
        navigate(PATHS.WORKFLOW_DETAIL(newWorkflowId));
      }
    } catch {
      // error is in Redux state
    }
  }, [retryWorkflow, navigate]);
  const [searchQuery, setSearchQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');

  // Filter workflows based on search query and status filter
  const filteredWorkflows = useMemo(() => {
    return workflows.filter((workflow) => {
      // Search filter — match on workflow ID or config name
      const cfgName = workflow.workflowCfgId ? configMap[workflow.workflowCfgId]?.name : undefined;
      const matchesSearch =
        searchQuery === '' ||
        workflow.workflowId.toLowerCase().includes(searchQuery.toLowerCase()) ||
        (cfgName && cfgName.toLowerCase().includes(searchQuery.toLowerCase()));

      // Status filter
      const matchesStatus =
        statusFilter === 'all' ||
        workflow.status?.toLowerCase() === statusFilter.toLowerCase();

      return matchesSearch && matchesStatus;
    });
  }, [workflows, searchQuery, statusFilter, configMap]);

  const hasWorkflows = workflows.length > 0;
  const hasConfigurations = configurations.length > 0;
  const showInitialLoading = !initialFetchComplete || loading || configurationsLoading;
  const showFirstRunOnboarding = !hasWorkflows && !hasConfigurations;
  const showReadyToRun = !hasWorkflows && hasConfigurations;
  const headerTitle = showFirstRunOnboarding ? 'Get started' : 'Executions';
  const headerDescription = showFirstRunOnboarding
    ? 'Set up the pieces for your first automation, then run it manually when the workflow is ready.'
    : 'Every workflow execution in one place. Inspect step-by-step logs, retry failed runs, or cancel ones in progress — filter by status, workflow, or time range to find what you need.';

  if (showInitialLoading) {
    return (
      <div className="space-y-6">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h1 className="wf-text-title font-bold text-slate-900">{headerTitle}</h1>
            <p className="mt-1 max-w-2xl text-sm text-slate-500">{headerDescription}</p>
          </div>
        </div>
        <SkeletonCardList count={5} />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="wf-text-title font-bold text-slate-900">{headerTitle}</h1>
          <p className="mt-1 max-w-2xl text-sm text-slate-500">{headerDescription}</p>
        </div>
        {!showFirstRunOnboarding && (
          <div className="flex flex-wrap items-center gap-2 sm:gap-3">
            <ViewDensityToggle />
            <Button variant="secondary" icon={RefreshCw} onClick={() => fetchWorkflows()} title="Refresh" />
            <Button icon={Zap} onClick={() => navigate(PATHS.TRIGGER_WORKFLOW)}>Execute</Button>
          </div>
        )}
      </div>

      {error && <ErrorBanner message={error} onDismiss={clearError} />}
      {configurationsError && <ErrorBanner message={configurationsError} onDismiss={clearConfigurationsError} />}

      {showFirstRunOnboarding ? (
        <FirstRunOnboarding onNavigate={navigate} />
      ) : showReadyToRun ? (
        <EmptyState
          icon={Workflow}
          title="Ready for your first run"
          description="You have service templates available. Start a run to test one now, or create another service before launching."
          actionLabel="Run Your First Service"
          actionIcon={Zap}
          onAction={() => navigate(PATHS.TRIGGER_WORKFLOW)}
          secondaryActionLabel="Manage Workflows"
          secondaryActionIcon={Settings}
          onSecondaryAction={() => navigate(PATHS.CONFIGURATIONS)}
        />
      ) : (
        <>
          <FilterBar
            workflows={workflows}
            filteredWorkflows={filteredWorkflows}
            searchQuery={searchQuery}
            onSearchChange={setSearchQuery}
            statusFilter={statusFilter}
            onStatusFilterChange={setStatusFilter}
          />
          <WorkflowTable workflows={filteredWorkflows} configMap={configMap} onCancel={handleCancel} onRetry={handleRetry} />
          {hasMore && (
            <div className="flex justify-center py-4">
              <Button variant="secondary" onClick={() => loadMore()} disabled={loadingMore}>
                {loadingMore ? 'Loading...' : 'Load More Workflows'}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  );
};

export default DashboardPage;
