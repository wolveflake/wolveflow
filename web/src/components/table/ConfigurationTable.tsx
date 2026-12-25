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
} from '@tanstack/react-table';
import { useNavigate } from 'react-router-dom';
import {
  ArrowUpDown,
  ArrowUp,
  ArrowDown,
  ChevronLeft,
  ChevronRight,
  Pencil,
  Trash2,
} from 'lucide-react';
import { useViewDensity } from '../../contexts/ViewDensityContext';
import type { WorkflowConfiguration } from '../../types/configuration';

interface ConfigurationTableProps {
  configurations: WorkflowConfiguration[];
  onDelete?: (configId: string) => void;
}

export const ConfigurationTable = ({
  configurations,
  onDelete,
}: ConfigurationTableProps) => {
  const navigate = useNavigate();
  const { density } = useViewDensity();
  const [sorting, setSorting] = useState<SortingState>([
    { id: 'name', desc: false },
  ]);

  const isCompact = density === 'compact';

  const columns = useMemo<ColumnDef<WorkflowConfiguration>[]>(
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
            <div className="font-medium text-sm text-slate-900">
              {row.original.name}
            </div>
            {row.original.description && (
              <div className="text-xs text-slate-500 truncate max-w-xs">
                {row.original.description}
              </div>
            )}
          </div>
        ),
      },
      {
        accessorKey: 'id',
        header: 'Config ID',
        cell: ({ getValue }) => (
          <span className="font-mono text-xs text-slate-600 truncate max-w-xs block">
            {(getValue() as string) || '-'}
          </span>
        ),
      },
      {
        id: 'steps',
        header: 'Steps',
        accessorFn: (row) => row.steps?.length || 0,
        cell: ({ getValue }) => (
          <span className="inline-flex items-center px-2 py-0.5 text-xs font-semibold rounded-full border bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]">
            {getValue() as number}
          </span>
        ),
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row }) => (
          <div className="flex items-center space-x-1">
            <button
              onClick={(e) => {
                e.stopPropagation();
                if (row.original.id)
                  navigate(PATHS.CONFIGURATION_EDIT(row.original.id));
              }}
              className="p-1 text-slate-400 hover:text-[var(--wf-accent)] hover:bg-[var(--wf-primary-soft-bg)] rounded transition-colors"
              title="Edit configuration"
            >
              <Pencil size={14} />
            </button>
            {onDelete && (
              <button
                onClick={(e) => {
                  e.stopPropagation();
                  onDelete(row.original.id || '');
                }}
                className="p-1 text-slate-400 hover:text-red-600 hover:bg-red-50 rounded transition-colors"
                title="Delete configuration"
              >
                <Trash2 size={14} />
              </button>
            )}
          </div>
        ),
      },
    ],
    [isCompact, navigate, onDelete]
  );

  const table = useReactTable({
    data: configurations,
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
                        : flexRender(
                            header.column.columnDef.header,
                            header.getContext()
                          )}
                    </th>
                  ))}
                </tr>
              ))}
            </thead>
            <tbody className="bg-white divide-y divide-slate-200">
              {table.getRowModel().rows.map((row) => (
                <tr
                  key={row.id}
                  onClick={() => {
                    if (row.original.id)
                      navigate(PATHS.CONFIGURATION_EDIT(row.original.id));
                  }}
                  className="hover:bg-slate-50 cursor-pointer transition-colors"
                >
                  {row.getVisibleCells().map((cell) => (
                    <td key={cell.id} className={rowPadding}>
                      {flexRender(
                        cell.column.columnDef.cell,
                        cell.getContext()
                      )}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {table.getRowModel().rows.length === 0 && (
          <div className="text-center py-12 text-slate-500">
            <p className="text-sm">No configurations found</p>
          </div>
        )}
      </div>

      {table.getPageCount() > 1 && (
        <div className="flex items-center justify-between">
          <div className="text-xs text-slate-600">
            Showing{' '}
            {table.getState().pagination.pageIndex *
              table.getState().pagination.pageSize +
              1}{' '}
            to{' '}
            {Math.min(
              (table.getState().pagination.pageIndex + 1) *
                table.getState().pagination.pageSize,
              configurations.length
            )}{' '}
            of {configurations.length} configurations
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
              Page {table.getState().pagination.pageIndex + 1} of{' '}
              {table.getPageCount()}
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
