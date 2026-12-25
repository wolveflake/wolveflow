import { Search, X, Filter } from 'lucide-react';
import type { WorkflowState } from '../../types';

interface FilterBarProps {
  workflows: WorkflowState[];
  filteredWorkflows: WorkflowState[];
  searchQuery: string;
  onSearchChange: (query: string) => void;
  statusFilter: string;
  onStatusFilterChange: (status: string) => void;
}

export const FilterBar = ({
  workflows,
  filteredWorkflows,
  searchQuery,
  onSearchChange,
  statusFilter,
  onStatusFilterChange,
}: FilterBarProps) => {
  const statusCounts = workflows.reduce((acc, workflow) => {
    const status = workflow.status?.toLowerCase() || 'unknown';
    acc[status] = (acc[status] || 0) + 1;
    return acc;
  }, {} as Record<string, number>);

  const totalCount = workflows.length;

  const statusOptions = [
    { value: 'all', label: 'All', count: totalCount },
    { value: 'running', label: 'Running', count: statusCounts.running || 0 },
    { value: 'completed', label: 'Completed', count: statusCounts.completed || 0 },
    { value: 'failed', label: 'Failed', count: statusCounts.failed || 0 },
    { value: 'pending', label: 'Pending', count: statusCounts.pending || 0 },
  ];

  const hasActiveFilters = searchQuery !== '' || statusFilter !== 'all';

  const clearFilters = () => {
    onSearchChange('');
    onStatusFilterChange('all');
  };

  return (
    <div className="wf-app-card p-4 md:p-5">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        {/* Search */}
        <div className="w-full max-w-xl">
          <div className="relative">
            <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none">
              <Search size={16} className="text-slate-400" />
            </div>
            <input
              type="text"
              placeholder="Search by service ID..."
              value={searchQuery}
              onChange={(e) => onSearchChange(e.target.value)}
              className="block h-9 w-full rounded-md border border-slate-300 pl-10 pr-3 text-sm text-slate-900 placeholder-slate-400 focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]"
            />
          </div>
        </div>

        {/* Status Filter Pills */}
        <div className="flex flex-wrap items-center gap-2">
          <Filter size={14} className="text-slate-400" />
          {statusOptions.map((option) => (
            <button
              key={option.value}
              onClick={() => onStatusFilterChange(option.value)}
              className={`h-8 rounded-full border px-3 text-sm font-medium transition-colors ${
                statusFilter === option.value
                  ? 'border-[var(--wf-primary-soft-border)] bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)]'
                  : 'bg-white text-slate-600 border-slate-300 hover:bg-slate-50'
              }`}
            >
              {option.label}{' '}
              <span className={statusFilter === option.value ? 'font-semibold' : 'opacity-70'}>
                ({option.count})
              </span>
            </button>
          ))}
        </div>

        {/* Clear Filters */}
        {hasActiveFilters && (
          <button
            onClick={clearFilters}
            className="inline-flex h-8 items-center space-x-1 rounded-md bg-slate-100 px-3 text-sm font-medium text-slate-600 transition-colors hover:bg-slate-200"
          >
            <X size={14} />
            <span>Clear</span>
          </button>
        )}
      </div>

      {/* Results Count */}
      {hasActiveFilters && (
        <div className="mt-3 pt-3 border-t border-slate-200">
          <p className="text-sm text-slate-600">
            Showing <span className="font-semibold">{filteredWorkflows.length}</span> of{' '}
            <span className="font-semibold">{totalCount}</span> services
          </p>
        </div>
      )}
    </div>
  );
};
