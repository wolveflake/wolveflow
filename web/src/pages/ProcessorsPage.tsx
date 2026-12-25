import { useState, useMemo, useEffect, useCallback } from 'react';
import { teamsAPI } from '../api/teams';
import { useNavigate } from 'react-router-dom';
import { useProcessors } from '../hooks/useProcessors';
import { ViewDensityToggle } from '../components/common/ViewDensityToggle';
import { SkeletonCardList } from '../components/loading/SkeletonCard';
import { ProcessorTable } from '../components/table/ProcessorTable';
import { RefreshCw, Plus, Search, Cpu } from 'lucide-react';
import { Button, EmptyState, ErrorBanner } from '../components/common';
import { PATHS } from '../routes/paths';

export const ProcessorsPage = () => {
  const navigate = useNavigate();
  const {
    processors,
    loading,
    error,
    fetchProcessors,
    deleteProcessor,
    clearError,
  } = useProcessors();

  useEffect(() => {
    fetchProcessors();
  }, [fetchProcessors]);

  const handleDelete = useCallback(
    async (processorId: string) => {
      if (!confirm('Are you sure you want to delete this processor?')) return;
      try {
        await deleteProcessor(processorId);
      } catch {
        // error is in Redux state
      }
    },
    [deleteProcessor]
  );

  const [searchQuery, setSearchQuery] = useState('');
  const [typeFilter, setTypeFilter] = useState('all');
  const [domainFilter, setDomainFilter] = useState('all');
  const [groupByDomain, setGroupByDomain] = useState(true);
  const [domainOwners, setDomainOwners] = useState<Record<string, string>>({});

  // Owning team per domain, for the group headers. Best-effort: without it the
  // headers still render, just without ownership.
  useEffect(() => {
    teamsAPI
      .listDomains()
      .then((resp) => {
        const owners: Record<string, string> = {};
        for (const domain of resp.domains ?? []) {
          owners[domain.id.trim().toLowerCase()] = (
            domain.ownerTeam || 'default'
          )
            .trim()
            .toLowerCase();
        }
        setDomainOwners(owners);
      })
      .catch(() => setDomainOwners({}));
  }, []);

  // Every domain actually in use, so the filter reflects the processor list
  // rather than the registered-domain list — a processor may name a domain
  // that was never registered, and that is a valid state.
  // One domain means one group, which is a header and no information.
  const canGroup = useMemo(
    () =>
      new Set(processors.map((p) => p.domain?.trim() || 'default')).size > 1,
    [processors]
  );

  const domainOptions = useMemo(() => {
    const seen = new Set(processors.map((p) => p.domain?.trim() || 'default'));
    return Array.from(seen).sort();
  }, [processors]);

  const filteredProcessors = useMemo(() => {
    return processors.filter((processor) => {
      const matchesSearch =
        searchQuery === '' ||
        processor.id.toLowerCase().includes(searchQuery.toLowerCase());

      const processorType = processor.http
        ? 'http'
        : processor.delayed
          ? 'delayed'
          : '';
      const matchesType =
        typeFilter === 'all' || processorType === typeFilter.toLowerCase();

      const matchesDomain =
        domainFilter === 'all' ||
        (processor.domain?.trim() || 'default') === domainFilter;

      return matchesSearch && matchesType && matchesDomain;
    });
  }, [processors, searchQuery, typeFilter, domainFilter]);

  if (loading && processors.length === 0) {
    return (
      <div className="space-y-6">
        <div className="flex flex-col gap-3 sm:flex-row sm:justify-between sm:items-center">
          <div>
            <h1 className="wf-text-title font-bold text-slate-900">
              Processors
            </h1>
            <p className="mt-1 max-w-2xl text-sm text-slate-500">
              Processors are the building blocks of services — each one performs
              a single step, like calling an API, transforming data, or posting
              a message. Define a processor once here, then reuse it across any
              service.
            </p>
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
          <h1 className="wf-text-title font-bold text-slate-900">Processors</h1>
          <p className="mt-1 max-w-2xl text-sm text-slate-500">
            Processors are the building blocks of services — each one performs a
            single step, like calling an API, transforming data, or posting a
            message. Define a processor once here, then reuse it across any
            service.
          </p>
        </div>
        <div className="flex flex-shrink-0 items-center space-x-3 whitespace-nowrap">
          <ViewDensityToggle />
          <Button
            variant="secondary"
            icon={RefreshCw}
            onClick={() => fetchProcessors()}
            title="Refresh"
            className="px-3"
          />
          <Button icon={Plus} onClick={() => navigate(PATHS.PROCESSORS_NEW)}>
            New Processor
          </Button>
        </div>
      </div>

      {error && <ErrorBanner message={error} onDismiss={clearError} />}

      {processors.length === 0 ? (
        <EmptyState
          icon={Cpu}
          title="No processors yet"
          description="Processors define how service steps are executed — via HTTP lambdas, delays, or manual approval."
          actionLabel="Create Your First Processor"
          actionIcon={Plus}
          onAction={() => navigate(PATHS.PROCESSORS_NEW)}
        />
      ) : (
        <>
          {/* Search and filter bar */}
          <div className="flex items-center space-x-4">
            <div className="relative flex-1 max-w-md">
              <Search
                size={14}
                className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400"
              />
              <input
                type="text"
                placeholder="Search processors by ID..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="w-full pl-9 pr-4 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
              />
            </div>
            <select
              value={typeFilter}
              onChange={(e) => setTypeFilter(e.target.value)}
              className="px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none bg-white"
            >
              <option value="all">All Types</option>
              <option value="http">HTTP</option>
              <option value="delayed">Delayed</option>
            </select>
            {canGroup && (
              <button
                type="button"
                onClick={() => setGroupByDomain((prev) => !prev)}
                className={`px-3 py-2 text-xs border rounded-lg outline-none transition-colors ${
                  groupByDomain
                    ? 'border-[var(--wf-accent)] text-[var(--wf-accent)] bg-[var(--wf-primary-soft-bg)]'
                    : 'border-slate-300 bg-white text-slate-600 hover:text-slate-900'
                }`}
                title="Group processors under their domain"
              >
                Group by domain
              </button>
            )}
            {domainOptions.length > 1 && (
              <select
                value={domainFilter}
                onChange={(e) => setDomainFilter(e.target.value)}
                className="px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none bg-white"
              >
                <option value="all">All Domains</option>
                {domainOptions.map((domain) => (
                  <option key={domain} value={domain}>
                    {domain}
                  </option>
                ))}
              </select>
            )}
          </div>

          <ProcessorTable
            processors={filteredProcessors}
            onDelete={handleDelete}
            groupByDomain={canGroup && groupByDomain}
            domainOwners={domainOwners}
          />
        </>
      )}
    </div>
  );
};

export default ProcessorsPage;
