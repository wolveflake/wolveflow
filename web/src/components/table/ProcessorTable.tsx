import { Fragment, useMemo, useState } from 'react';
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
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Pencil,
  Trash2,
} from 'lucide-react';
import { useViewDensity } from '../../contexts/ViewDensityContext';
import type { Processor } from '../../types/processor';

const ProcessorRowActions = ({
  processor,
  navigate,
  onDelete,
}: {
  processor: Processor;
  navigate: (to: string) => void;
  onDelete?: (processorId: string) => void;
}) => (
  <div className="flex items-center space-x-1">
    <button
      onClick={(e) => {
        e.stopPropagation();
        navigate(`/app/processors/${processor.id}/edit`);
      }}
      className="p-1 text-slate-400 hover:text-[var(--wf-accent)] hover:bg-[var(--wf-primary-soft-bg)] rounded transition-colors"
      title="Edit processor"
    >
      <Pencil size={14} />
    </button>
    {onDelete && (
      <button
        onClick={(e) => {
          e.stopPropagation();
          onDelete(processor.id);
        }}
        className="p-1 text-slate-400 hover:text-red-600 hover:bg-red-50 rounded transition-colors"
        title="Delete processor"
      >
        <Trash2 size={14} />
      </button>
    )}
  </div>
);

interface ProcessorTableProps {
  processors: Processor[];
  onDelete?: (processorId: string) => void;
  /**
   * Render one collapsible section per domain instead of a flat list.
   *
   * The domain column answers "which domain is this in" one row at a time;
   * grouping answers "what is in each domain", which is the question the
   * column was being scanned for. Off when every processor is in the default
   * domain, where a single group is pure overhead.
   */
  groupByDomain?: boolean;
  /** Owning team per domain id, for the section headers. */
  domainOwners?: Record<string, string>;
}

const LAMBDA_URL_PATTERNS: Record<string, string> = {
  '/v1/chatgpt/lambda': 'CHATGPT',
  '/v1/slack/lambda': 'SLACK',
  '/v1/telegram/lambda': 'TELEGRAM',
};

const getProcessorType = (processor: Processor): string => {
  if (processor.integration) {
    return processor.integration.integration.toUpperCase();
  }
  if (processor.http) {
    const url = processor.http.lambdas?.[0]?.url || '';
    for (const [pattern, type] of Object.entries(LAMBDA_URL_PATTERNS)) {
      if (url.includes(pattern)) return type;
    }
    return 'HTTP';
  }
  if (processor.delayed) return 'DELAYED';
  if (processor.approval) return 'APPROVAL';
  return 'UNKNOWN';
};

const formatProcessorType = (processor: Processor) => {
  const type = getProcessorType(processor);
  const colors: Record<string, string> = {
    HTTP: 'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    DELAYED: 'bg-amber-100 text-amber-800 border-amber-200',
    APPROVAL:
      'bg-[var(--wf-success-bg)] text-[var(--wf-success-text)] border-[var(--wf-success-border)]',
    CHATGPT:
      'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    SLACK:
      'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    TELEGRAM:
      'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    AI_ROUTER: 'bg-cyan-100 text-cyan-800 border-cyan-200',
  };
  return (
    <span
      className={`inline-flex items-center px-2 py-0.5 text-xs font-semibold rounded-full border ${colors[type] || 'bg-slate-100 text-slate-800 border-slate-200'}`}
    >
      {type}
    </span>
  );
};

const getProcessorSummary = (processor: Processor): string => {
  if (processor.integration) {
    return `${processor.integration.operation}, ${processor.integration.maxRetries || 0} retries`;
  }
  if (processor.http) {
    const type = getProcessorType(processor);
    if (type !== 'HTTP') {
      return `${type} lambda, ${processor.http.maxRetries || 0} retries`;
    }
    const count = processor.http.lambdas?.length || 0;
    return `${count} lambda${count !== 1 ? 's' : ''}, ${processor.http.maxRetries || 0} retries`;
  }
  if (processor.delayed) {
    return `${processor.delayed.durationMs}ms delay`;
  }
  if (processor.approval) {
    return 'Manual approval';
  }
  return '-';
};

export const ProcessorTable = ({
  processors,
  onDelete,
  groupByDomain = false,
  domainOwners = {},
}: ProcessorTableProps) => {
  const navigate = useNavigate();
  const { density } = useViewDensity();
  const [sorting, setSorting] = useState<SortingState>([
    { id: 'id', desc: false },
  ]);

  const isCompact = density === 'compact';

  const columns = useMemo<ColumnDef<Processor>[]>(
    () => [
      {
        accessorKey: 'id',
        header: ({ column }) => (
          <button
            className="flex items-center space-x-1 hover:text-slate-900"
            onClick={() => column.toggleSorting(column.getIsSorted() === 'asc')}
          >
            <span>ID</span>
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
          <span className="font-medium text-sm text-slate-900 font-mono">
            {getValue() as string}
          </span>
        ),
      },
      ...(groupByDomain
        ? []
        : [
            {
              id: 'domain',
              header: 'Domain',
              // Unset renders as "default" rather than blank: an empty domain is a
              // real domain, not missing data, and it is the one every service can
              // reach without a grant.
              accessorFn: (processor) => processor.domain?.trim() || 'default',
              cell: ({ getValue }) => (
                <span className="text-xs font-mono text-slate-600">
                  {getValue() as string}
                </span>
              ),
            } as ColumnDef<Processor>,
          ]),
      {
        id: 'type',
        header: 'Type',
        cell: ({ row }) => formatProcessorType(row.original),
        sortingFn: (a, b) =>
          getProcessorType(a.original).localeCompare(
            getProcessorType(b.original)
          ),
      },
      {
        id: 'summary',
        header: 'Summary',
        cell: ({ row }) => (
          <span className="text-xs text-slate-600">
            {getProcessorSummary(row.original)}
          </span>
        ),
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row }) => (
          <ProcessorRowActions
            processor={row.original}
            navigate={navigate}
            onDelete={onDelete}
          />
        ),
      },
    ],
    [isCompact, navigate, onDelete, groupByDomain]
  );

  const table = useReactTable({
    data: processors,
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
  const visibleColumnCount = table.getVisibleFlatColumns().length;

  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const toggleGroup = (domain: string) =>
    setCollapsed((prev) => ({ ...prev, [domain]: !prev[domain] }));

  // Grouped mode shows every row: sections are collapsible, which handles a
  // long list better than paging does once rows are grouped — paging would cut
  // a domain in half across pages.
  const groups = useMemo(() => {
    if (!groupByDomain) return [];
    const byDomain = new Map<string, Processor[]>();
    for (const row of table.getSortedRowModel().rows) {
      const domain = row.original.domain?.trim() || 'default';
      const bucket = byDomain.get(domain);
      if (bucket) bucket.push(row.original);
      else byDomain.set(domain, [row.original]);
    }
    return [...byDomain.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  }, [groupByDomain, table, processors, sorting]);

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
              {groupByDomain
                ? groups.map(([domain, rows]) => {
                    const owner = domainOwners[domain] || 'default';
                    const isCollapsed = collapsed[domain];
                    return (
                      <Fragment key={domain}>
                        <tr
                          onClick={() => toggleGroup(domain)}
                          className="bg-slate-50 cursor-pointer hover:bg-slate-100 transition-colors"
                        >
                          <td
                            colSpan={visibleColumnCount}
                            className="px-6 py-3"
                          >
                            <div className="flex items-center gap-2">
                              {isCollapsed ? (
                                <ChevronRight
                                  size={14}
                                  className="text-slate-400"
                                />
                              ) : (
                                <ChevronDown
                                  size={14}
                                  className="text-slate-400"
                                />
                              )}
                              <span className="font-mono text-base font-semibold tracking-tight text-slate-900">
                                {domain}
                              </span>
                              {/* Ownership is what makes a domain consequential:
                                  an owned domain restricts who may call the
                                  processors inside it. */}
                              {owner === 'default' ? (
                                <span className="text-xs text-slate-500">
                                  unowned · callable by every service
                                </span>
                              ) : (
                                <span className="text-xs text-slate-500">
                                  owned by{' '}
                                  <span className="font-medium">{owner}</span>
                                </span>
                              )}
                              <span className="ml-auto text-xs text-slate-400">
                                {rows.length}
                              </span>
                            </div>
                          </td>
                        </tr>
                        {!isCollapsed &&
                          rows.map((processor) => (
                            <tr
                              key={processor.id}
                              onClick={() =>
                                navigate(`/app/processors/${processor.id}`)
                              }
                              className="hover:bg-slate-50 cursor-pointer transition-colors"
                            >
                              <td className={rowPadding}>
                                <span className="font-medium text-sm text-slate-900 font-mono">
                                  {processor.id}
                                </span>
                              </td>
                              <td className={rowPadding}>
                                {formatProcessorType(processor)}
                              </td>
                              <td className={rowPadding}>
                                <span className="text-xs text-slate-600">
                                  {getProcessorSummary(processor)}
                                </span>
                              </td>
                              <td className={rowPadding}>
                                <ProcessorRowActions
                                  processor={processor}
                                  navigate={navigate}
                                  onDelete={onDelete}
                                />
                              </td>
                            </tr>
                          ))}
                      </Fragment>
                    );
                  })
                : table.getRowModel().rows.map((row) => (
                    <tr
                      key={row.id}
                      onClick={() =>
                        navigate(`/app/processors/${row.original.id}`)
                      }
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
            <p className="text-sm">No processors found</p>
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
              processors.length
            )}{' '}
            of {processors.length} processors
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
