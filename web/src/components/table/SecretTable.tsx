import { useMemo, useState } from 'react';
import {
  useReactTable,
  getCoreRowModel,
  getSortedRowModel,
  getPaginationRowModel,
  flexRender,
  type ColumnDef,
  type SortingState,
} from '@tanstack/react-table';
import { ArrowUpDown, ArrowUp, ArrowDown, ChevronLeft, ChevronRight, ChevronDown, ChevronRight as ChevronRightIcon, Trash2, Pencil, X, Check } from 'lucide-react';
import { useViewDensity } from '../../contexts/ViewDensityContext';
import type { SecretInfo } from '../../types/trigger';

interface SecretTableProps {
  secrets: SecretInfo[];
  onDelete?: (name: string) => void;
  onDeleteKey?: (name: string, key: string) => void;
  onUpdateKey?: (name: string, key: string, value: string) => void;
}

const KeyRow = ({ secretName, keyName, onDeleteKey, onUpdateKey }: {
  secretName: string;
  keyName: string;
  onDeleteKey?: (name: string, key: string) => void;
  onUpdateKey?: (name: string, key: string, value: string) => void;
}) => {
  const [editing, setEditing] = useState(false);
  const [newValue, setNewValue] = useState('');

  const handleSave = () => {
    if (newValue && onUpdateKey) {
      onUpdateKey(secretName, keyName, newValue);
      setEditing(false);
      setNewValue('');
    }
  };

  return (
    <div className="flex items-center justify-between py-1.5 px-3 hover:bg-slate-50 rounded">
      <div className="flex items-center space-x-2">
        <span className="inline-flex items-center px-2 py-0.5 text-xs font-medium rounded-full bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border border-[var(--wf-primary-soft-border)]">
          {keyName}
        </span>
        <span className="text-xs text-slate-400">********</span>
      </div>
      <div className="flex items-center space-x-1">
        {editing ? (
          <div className="flex items-center space-x-1">
            <input
              type="password"
              value={newValue}
              onChange={(e) => setNewValue(e.target.value)}
              placeholder="New value"
              className="w-72 px-2 py-1 text-xs border border-slate-300 rounded focus:ring-1 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
              autoFocus
              onKeyDown={(e) => e.key === 'Enter' && handleSave()}
            />
            <button onClick={handleSave} className="p-1 text-green-600 hover:bg-green-50 rounded" title="Save">
              <Check size={14} />
            </button>
            <button onClick={() => { setEditing(false); setNewValue(''); }} className="p-1 text-slate-400 hover:bg-slate-100 rounded" title="Cancel">
              <X size={14} />
            </button>
          </div>
        ) : (
          <>
            {onUpdateKey && (
              <button onClick={() => setEditing(true)} className="p-1 text-slate-400 hover:text-[var(--wf-accent)] hover:bg-[var(--wf-primary-soft-bg)] rounded transition-colors" title="Update value">
                <Pencil size={12} />
              </button>
            )}
            {onDeleteKey && (
              <button
                onClick={() => { if (confirm(`Delete key "${keyName}" from ${secretName}?`)) onDeleteKey(secretName, keyName); }}
                className="p-1 text-slate-400 hover:text-red-600 hover:bg-red-50 rounded transition-colors"
                title="Delete key"
              >
                <Trash2 size={12} />
              </button>
            )}
          </>
        )}
      </div>
    </div>
  );
};

export const SecretTable = ({ secrets, onDelete, onDeleteKey, onUpdateKey }: SecretTableProps) => {
  const { density } = useViewDensity();
  const [sorting, setSorting] = useState<SortingState>([
    { id: 'name', desc: false },
  ]);
  const [expandedRows, setExpandedRows] = useState<Record<string, boolean>>({});

  const isCompact = density === 'compact';

  const toggleExpand = (name: string) => {
    setExpandedRows(prev => ({ ...prev, [name]: !prev[name] }));
  };

  const columns = useMemo<ColumnDef<SecretInfo>[]>(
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
          <div className="flex items-center space-x-2">
            {expandedRows[row.original.name]
              ? <ChevronDown size={14} className="text-slate-400" />
              : <ChevronRightIcon size={14} className="text-slate-400" />}
            <span className="font-medium text-sm text-slate-900 font-mono">{row.original.name}</span>
          </div>
        ),
      },
      {
        accessorKey: 'keys',
        header: 'Keys',
        cell: ({ getValue }) => {
          const keys = getValue() as string[];
          return (
            <span className="text-xs text-slate-500">{keys.length} key{keys.length !== 1 ? 's' : ''}</span>
          );
        },
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row }) =>
          onDelete && (
            <button
              onClick={(e) => {
                e.stopPropagation();
                onDelete(row.original.name);
              }}
              className="p-1 text-slate-400 hover:text-red-600 hover:bg-red-50 rounded transition-colors"
              title="Delete secret"
            >
              <Trash2 size={14} />
            </button>
          ),
      },
    ],
    [onDelete, expandedRows]
  );

  const table = useReactTable({
    data: secrets,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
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
                <>
                  <tr key={row.id} className="hover:bg-slate-50 cursor-pointer transition-colors" onClick={() => toggleExpand(row.original.name)}>
                    {row.getVisibleCells().map((cell) => (
                      <td key={cell.id} className={rowPadding}>
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </td>
                    ))}
                  </tr>
                  {expandedRows[row.original.name] && (
                    <tr key={`${row.id}-keys`}>
                      <td colSpan={columns.length} className="bg-slate-50 px-6 py-2 border-b border-slate-100">
                        <div className="space-y-0.5">
                          {row.original.keys.map((keyName) => (
                            <KeyRow
                              key={keyName}
                              secretName={row.original.name}
                              keyName={keyName}
                              onDeleteKey={onDeleteKey}
                              onUpdateKey={onUpdateKey}
                            />
                          ))}
                          {row.original.keys.length === 0 && (
                            <p className="text-xs text-slate-400 py-2">No keys</p>
                          )}
                        </div>
                      </td>
                    </tr>
                  )}
                </>
              ))}
            </tbody>
          </table>
        </div>

        {table.getRowModel().rows.length === 0 && (
          <div className="text-center py-12 text-slate-500">
            <p className="text-sm">No secrets found</p>
          </div>
        )}
      </div>

      {table.getPageCount() > 1 && (
        <div className="flex items-center justify-between">
          <div className="text-xs text-slate-600">
            Showing {table.getState().pagination.pageIndex * table.getState().pagination.pageSize + 1} to{' '}
            {Math.min(
              (table.getState().pagination.pageIndex + 1) * table.getState().pagination.pageSize,
              secrets.length
            )}{' '}
            of {secrets.length} secrets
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
