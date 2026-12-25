import { useMemo, useState } from 'react';
import {
  useReactTable,
  getCoreRowModel,
  getSortedRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  flexRender,
  type ColumnDef,
  type SortingState,
} from '@tanstack/react-table';
import { useNavigate } from 'react-router-dom';
import { ArrowUpDown, ArrowUp, ArrowDown, ChevronLeft, ChevronRight, ToggleLeft, ToggleRight, Pencil, Trash2 } from 'lucide-react';
import { useViewDensity } from '../../contexts/ViewDensityContext';
import type { Trigger } from '../../types/trigger';

interface TriggerTableProps {
  triggers: Trigger[];
  onEnable?: (triggerId: string) => void;
  onDisable?: (triggerId: string) => void;
  onDelete?: (triggerId: string) => void;
}

const formatTriggerType = (type: string) => {
  const normalized = type?.replace('TRIGGER_TYPE_', '') || 'UNKNOWN';
  const colors: Record<string, string> = {
    CRON: 'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    WEBHOOK: 'bg-amber-100 text-amber-800 border-amber-200',
    SLACK: 'bg-[var(--wf-success-bg)] text-[var(--wf-success-text)] border-[var(--wf-success-border)]',
    WHATSAPP: 'bg-emerald-100 text-emerald-800 border-emerald-200',
  };
  return (
    <span className={`inline-flex items-center px-2 py-0.5 text-xs font-semibold rounded-full border ${colors[normalized] || 'bg-slate-100 text-slate-800 border-slate-200'}`}>
      {normalized}
    </span>
  );
};

const formatTriggerStatus = (status: string) => {
  const normalized = status?.replace('TRIGGER_STATUS_', '') || 'UNKNOWN';
  const colors: Record<string, string> = {
    ENABLED: 'bg-green-100 text-green-800 border-green-200',
    DISABLED: 'bg-slate-100 text-slate-600 border-slate-200',
    ERROR: 'bg-red-100 text-red-800 border-red-200',
  };
  return (
    <span className={`inline-flex items-center px-2 py-0.5 text-xs font-semibold rounded-full border ${colors[normalized] || 'bg-slate-100 text-slate-800 border-slate-200'}`}>
      {normalized}
    </span>
  );
};

export const TriggerTable = ({ triggers, onEnable, onDisable, onDelete }: TriggerTableProps) => {
  const navigate = useNavigate();
  const { density } = useViewDensity();
  const [sorting, setSorting] = useState<SortingState>([
    { id: 'mtime', desc: true },
  ]);

  const isCompact = density === 'compact';

  const formatTimestamp = (timestamp: number) => {
    if (!timestamp) return '-';
    const ms = typeof timestamp === 'string' ? parseInt(timestamp, 10) : timestamp;
    if (isNaN(ms)) return '-';
    return new Date(ms).toLocaleString();
  };

  const columns = useMemo<ColumnDef<Trigger>[]>(
    () => [
      {
        accessorKey: 'name',
        header: ({ column }) => (
          <button
            className="flex items-center space-x-1 hover:text-slate-900"
            onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
          >
            <span>Name</span>
            {column.getIsSorted() === 'asc' ? (
              <ArrowUp size={14} />
            ) : column.getIsSorted() === 'desc' ? (
              <ArrowDown size={14} />
            ) : (
              <ArrowUpDown size={14} className="opacity-50" />
            )}
          </button>
        ),
        cell: ({ row }) => (
          <div>
            <div className="font-medium text-sm text-slate-900">{row.original.name}</div>
            {row.original.description && (
              <div className="text-xs text-slate-500 truncate max-w-xs">{row.original.description}</div>
            )}
          </div>
        ),
      },
      {
        accessorKey: 'type',
        header: 'Type',
        cell: ({ getValue }) => formatTriggerType(getValue() as string),
      },
      {
        accessorKey: 'status',
        header: 'Status',
        cell: ({ getValue }) => formatTriggerStatus(getValue() as string),
      },
      {
        accessorKey: 'owner',
        header: 'Owner',
        cell: ({ getValue }) => (
          <span className="text-xs text-slate-600">{(getValue() as string) || '-'}</span>
        ),
      },
      {
        accessorKey: 'mtime',
        header: ({ column }) => (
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
        ),
        cell: ({ getValue }) => (
          <span className="text-xs text-slate-500">{formatTimestamp(getValue() as number)}</span>
        ),
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row }) => {
          const status = (row.original.status || '').replace('TRIGGER_STATUS_', '');
          const id = row.original.triggerId;
          const isEnabled = status === 'ENABLED';
          const canEnable = !!row.original.workflowCfgId;

          return (
            <div className="flex items-center space-x-1">
              <button
                onClick={(e) => { e.stopPropagation(); navigate(`/app/triggers/${id}/edit`); }}
                className="p-1 text-slate-400 hover:text-[var(--wf-accent)] hover:bg-[var(--wf-primary-soft-bg)] rounded transition-colors"
                title="Edit trigger"
              >
                <Pencil size={14} />
              </button>
              {isEnabled && onDisable && (
                <button
                  onClick={(e) => { e.stopPropagation(); onDisable(id); }}
                  className="p-1 text-slate-500 hover:text-amber-600 hover:bg-amber-50 rounded transition-colors"
                  title="Disable trigger"
                >
                  <ToggleRight size={16} />
                </button>
              )}
              {!isEnabled && onEnable && (
                <button
                  onClick={(e) => {
                    e.stopPropagation();
                    if (canEnable) onEnable(id);
                  }}
                  disabled={!canEnable}
                  className={`p-1 rounded transition-colors ${
                    canEnable
                      ? 'text-slate-400 hover:text-green-600 hover:bg-green-50'
                      : 'text-slate-300 cursor-not-allowed'
                  }`}
                  title={canEnable ? 'Enable trigger' : 'Assign a workflow before enabling'}
                >
                  <ToggleLeft size={16} />
                </button>
              )}
              {onDelete && (
                <button
                  onClick={(e) => { e.stopPropagation(); onDelete(id); }}
                  className="p-1 text-slate-400 hover:text-red-600 hover:bg-red-50 rounded transition-colors"
                  title="Delete trigger"
                >
                  <Trash2 size={14} />
                </button>
              )}
            </div>
          );
        },
      },
    ],
    [isCompact, onEnable, onDisable, onDelete]
  );

  const table = useReactTable({
    data: triggers,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    initialState: {
      pagination: { pageSize: isCompact ? 15 : 10 },
    },
  });

  const rowPadding = isCompact ? 'px-6 py-2' : 'px-6 py-4';

  return (
    <div className="space-y-4">
      <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
        <div className="overflow-x-auto">
          <table className="min-w-full divide-y divide-slate-200">
            <thead className="bg-slate-50">
              {table.getHeaderGroups().map((headerGroup) => (
                <tr key={headerGroup.id}>
                  {headerGroup.headers.map((header) => (
                    <th
                      key={header.id}
                      className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider"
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
                  onClick={() => navigate(`/app/triggers/${row.original.triggerId}`)}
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

        {table.getRowModel().rows.length === 0 && (
          <div className="text-center py-12 text-slate-500">
            <p className="text-sm">No triggers found</p>
          </div>
        )}
      </div>

      {table.getPageCount() > 1 && (
        <div className="flex items-center justify-between">
          <div className="text-xs text-slate-600">
            Showing {table.getState().pagination.pageIndex * table.getState().pagination.pageSize + 1} to{' '}
            {Math.min(
              (table.getState().pagination.pageIndex + 1) * table.getState().pagination.pageSize,
              triggers.length
            )}{' '}
            of {triggers.length} triggers
          </div>
          <div className="flex items-center space-x-2">
            <button
              onClick={() => table.previousPage()}
              disabled={!table.getCanPreviousPage()}
              className="px-3 py-1.5 text-xs font-medium text-slate-700 bg-white border border-slate-300 rounded-md hover:bg-slate-50 disabled:opacity-50 disabled:cursor-not-allowed transition-all"
            >
              <ChevronLeft size={14} />
            </button>
            <span className="text-xs text-slate-600">
              Page {table.getState().pagination.pageIndex + 1} of {table.getPageCount()}
            </span>
            <button
              onClick={() => table.nextPage()}
              disabled={!table.getCanNextPage()}
              className="px-3 py-1.5 text-xs font-medium text-slate-700 bg-white border border-slate-300 rounded-md hover:bg-slate-50 disabled:opacity-50 disabled:cursor-not-allowed transition-all"
            >
              <ChevronRight size={14} />
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
