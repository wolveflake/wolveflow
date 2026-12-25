import { useMemo, useState } from 'react';
import { PATHS } from '../../routes/paths';
import {
  useReactTable,
  getCoreRowModel,
  getSortedRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  flexRender,
  type ColumnDef,
  type SortingState,
  type ColumnFiltersState,
} from '@tanstack/react-table';
import { useNavigate } from 'react-router-dom';
import { ArrowUpDown, ArrowUp, ArrowDown, ChevronLeft, ChevronRight, XCircle, RefreshCw } from 'lucide-react';
import { StatusBadge } from '../common/StatusBadge';
import { useViewDensity } from '../../contexts/ViewDensityContext';
import type { WorkflowState } from '../../types';

interface WorkflowTableProps {
  workflows: WorkflowState[];
  configMap?: Record<string, { name: string; description?: string }>;
  onCancel?: (workflowId: string) => void;
  onRetry?: (workflowId: string) => void;
}

export const WorkflowTable = ({ workflows, configMap, onCancel, onRetry }: WorkflowTableProps) => {
  const navigate = useNavigate();
  const { density } = useViewDensity();
  const [sorting, setSorting] = useState<SortingState>([
    { id: 'mtime', desc: true }, // Default: newest first
  ]);
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([]);

  const isCompact = density === 'compact';

  const formatTimestamp = (timestamp: number) => {
    const ms = typeof timestamp === 'string' ? parseInt(timestamp, 10) : timestamp;
    if (isNaN(ms)) return '-';
    return new Date(ms).toLocaleString();
  };

  const columns = useMemo<ColumnDef<WorkflowState>[]>(
    () => [
      {
        accessorKey: 'workflowId',
        header: ({ column }) => {
          return (
            <button
              className="flex items-center space-x-1 hover:text-slate-900"
              onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
            >
              <span>Service ID</span>
              {column.getIsSorted() === 'asc' ? (
                <ArrowUp size={14} />
              ) : column.getIsSorted() === 'desc' ? (
                <ArrowDown size={14} />
              ) : (
                <ArrowUpDown size={14} className="opacity-50" />
              )}
            </button>
          );
        },
        cell: ({ row }) => {
          const id = row.original.workflowId;
          const cfg = row.original.workflowCfgId ? configMap?.[row.original.workflowCfgId] : undefined;
          return (
            <div>
              {cfg?.name && (
                <div className="font-medium text-sm text-slate-900">{cfg.name}</div>
              )}
              {cfg?.description && (
                <div className="text-xs text-slate-500 truncate max-w-xs">{cfg.description}</div>
              )}
              <div className="font-mono text-xs text-slate-400 truncate max-w-xs">{id}</div>
            </div>
          );
        },
      },
      {
        accessorKey: 'status',
        header: ({ column }) => {
          return (
            <button
              className="flex items-center space-x-1 hover:text-slate-900"
              onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
            >
              <span>Status</span>
              {column.getIsSorted() === 'asc' ? (
                <ArrowUp size={14} />
              ) : column.getIsSorted() === 'desc' ? (
                <ArrowDown size={14} />
              ) : (
                <ArrowUpDown size={14} className="opacity-50" />
              )}
            </button>
          );
        },
        cell: ({ getValue }) => <StatusBadge status={getValue() as string} size={isCompact ? 'sm' : 'md'} />,
        filterFn: 'equals',
      },
      {
        accessorKey: 'currentStep',
        header: 'Current Step',
        cell: ({ getValue }) => {
          const value = getValue();
          return value ? (
            <span className="text-sm text-slate-600">{value as string}</span>
          ) : (
            <span className="text-sm italic text-slate-400">None</span>
          );
        },
      },
      {
        accessorKey: 'mtime',
        header: ({ column }) => {
          return (
            <button
              className="flex items-center space-x-1 hover:text-slate-900"
              onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
            >
              <span>Last Modified</span>
              {column.getIsSorted() === 'asc' ? (
                <ArrowUp size={14} />
              ) : column.getIsSorted() === 'desc' ? (
                <ArrowDown size={14} />
              ) : (
                <ArrowUpDown size={14} className="opacity-50" />
              )}
            </button>
          );
        },
        cell: ({ getValue }) => (
          <span className="text-sm text-slate-500">
            {formatTimestamp(getValue() as number)}
          </span>
        ),
      },
      {
        accessorKey: 'error',
        header: 'Error',
        cell: ({ getValue }) => {
          const error = getValue();
          return error ? (
            <div className="max-w-xs truncate text-sm text-red-600" title={error as string}>
              {error as string}
            </div>
          ) : null;
        },
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row }) => {
          const status = (row.original.status || '').toLowerCase();
          const id = row.original.workflowId;
          const canCancel = status === 'running';
          const canRetry = status === 'failed' || status === 'completed' || status === 'paused';

          return (
            <div className="flex items-center space-x-1">
              {canCancel && onCancel && (
                <button
                  onClick={(e) => { e.stopPropagation(); onCancel(id); }}
                  className="p-1 text-red-500 hover:text-red-700 hover:bg-red-50 rounded transition-colors"
                  title="Cancel service"
                >
                  <XCircle size={14} />
                </button>
              )}
              {canRetry && onRetry && (
                <button
                  onClick={(e) => { e.stopPropagation(); onRetry(id); }}
                  className="p-1 text-[var(--wf-accent)] hover:text-[var(--wf-primary-soft-text)] hover:bg-[var(--wf-primary-soft-bg)] rounded transition-colors"
                  title="Retry service"
                >
                  <RefreshCw size={14} />
                </button>
              )}
            </div>
          );
        },
      },
    ],
    [isCompact, configMap, onCancel, onRetry]
  );

  const table = useReactTable({
    data: workflows,
    columns,
    state: {
      sorting,
      columnFilters,
    },
    onSortingChange: setSorting,
    onColumnFiltersChange: setColumnFilters,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    initialState: {
      pagination: {
        pageSize: isCompact ? 15 : 10,
      },
    },
  });

  const rowPadding = isCompact ? 'px-6 py-2' : 'px-6 py-4';

  return (
    <div className="space-y-4">
      {/* Table */}
      <div className="wf-app-card overflow-hidden">
        <div className="overflow-x-auto">
          <table className="min-w-full divide-y divide-slate-200">
            <thead className="sticky top-0 z-10 bg-slate-50">
              {table.getHeaderGroups().map((headerGroup) => (
                <tr key={headerGroup.id}>
                  {headerGroup.headers.map((header) => (
                    <th
                      key={header.id}
                      className="px-6 py-3 text-left text-[11px] font-semibold uppercase tracking-wide text-slate-700"
                    >
                      {header.isPlaceholder
                        ? null
                        : flexRender(header.column.columnDef.header, header.getContext())}
                    </th>
                  ))}
                </tr>
              ))}
            </thead>
            <tbody className="bg-white divide-y divide-slate-200">
              {table.getRowModel().rows.map((row) => (
                <tr
                  key={row.id}
                  onClick={() => navigate(PATHS.WORKFLOW_DETAIL(row.original.workflowId))}
                  className="hover:bg-slate-50 cursor-pointer transition-colors"
                >
                  {row.getVisibleCells().map((cell) => (
                    <td key={cell.id} className={rowPadding}>
                      {flexRender(cell.column.columnDef.cell, cell.getContext())}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {/* Empty State */}
        {table.getRowModel().rows.length === 0 && (
          <div className="text-center py-12 text-slate-500">
            <p className="text-base">No services found</p>
          </div>
        )}
      </div>

      {/* Pagination */}
      {table.getPageCount() > 1 && (
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="text-sm text-slate-600">
            Showing {table.getState().pagination.pageIndex * table.getState().pagination.pageSize + 1} to{' '}
            {Math.min(
              (table.getState().pagination.pageIndex + 1) * table.getState().pagination.pageSize,
              workflows.length
            )}{' '}
            of {workflows.length} workflows
          </div>
          <div className="flex items-center space-x-2">
            <button
              onClick={() => table.previousPage()}
              disabled={!table.getCanPreviousPage()}
              className="inline-flex h-8 items-center rounded-md border border-slate-300 bg-white px-3 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <ChevronLeft size={14} />
            </button>
            <span className="text-sm text-slate-600">
              Page {table.getState().pagination.pageIndex + 1} of {table.getPageCount()}
            </span>
            <button
              onClick={() => table.nextPage()}
              disabled={!table.getCanNextPage()}
              className="inline-flex h-8 items-center rounded-md border border-slate-300 bg-white px-3 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
            >
              <ChevronRight size={14} />
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
