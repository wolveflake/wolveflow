import { useState, useEffect } from 'react';
import { AlertTriangle, Clock, ChevronDown, ChevronRight, Activity, Loader2 } from 'lucide-react';
import { apiClient } from '../../api/client';

interface TraceSpan {
  traceID: string;
  spanID: string;
  operationName: string;
  serviceName: string;
  startTime: number; // microseconds
  duration: number;  // microseconds
  tags: Record<string, string>;
  logs: Array<{ timestamp: number; fields: Array<{ key: string; value: string }> }>;
  hasError: boolean;
  children: TraceSpan[];
  depth: number;
}

interface TraceViewerProps {
  traceId: string;
  onClose?: () => void;
}

// Parse Tempo's OTLP JSON response into a flat list of spans
function parseTempoTrace(data: any): TraceSpan[] {
  const spans: TraceSpan[] = [];

  // Tempo returns data in OTLP format: { batches: [...] } or { resourceSpans: [...] }
  const resourceSpans = data?.batches || data?.resourceSpans || [];

  for (const rs of resourceSpans) {
    // Extract service name from resource attributes
    const resourceAttrs = rs.resource?.attributes || [];
    const serviceNameAttr = resourceAttrs.find((a: any) => a.key === 'service.name');
    const serviceName = serviceNameAttr?.value?.stringValue || 'unknown';

    const scopeSpans = rs.scopeSpans || rs.instrumentationLibrarySpans || [];
    for (const ss of scopeSpans) {
      for (const span of ss.spans || []) {
        const tags: Record<string, string> = {};
        for (const attr of span.attributes || []) {
          const val = attr.value?.stringValue || attr.value?.intValue?.toString() || attr.value?.boolValue?.toString() || '';
          tags[attr.key] = val;
        }

        const hasError = span.status?.code === 2 || span.status?.code === 'STATUS_CODE_ERROR';

        const logs: Array<{ timestamp: number; fields: Array<{ key: string; value: string }> }> = [];
        for (const event of span.events || []) {
          const fields = (event.attributes || []).map((a: any) => ({
            key: a.key,
            value: a.value?.stringValue || a.value?.intValue?.toString() || '',
          }));
          logs.push({
            timestamp: parseInt(event.timeUnixNano || '0') / 1000, // nano to micro
            fields: [{ key: 'name', value: event.name || '' }, ...fields],
          });
        }

        spans.push({
          traceID: span.traceId || '',
          spanID: span.spanId || '',
          operationName: span.name || '',
          serviceName,
          startTime: parseInt(span.startTimeUnixNano || '0') / 1000,
          duration: (parseInt(span.endTimeUnixNano || '0') - parseInt(span.startTimeUnixNano || '0')) / 1000,
          tags,
          logs,
          hasError,
          children: [],
          depth: 0,
        });
      }
    }
  }

  // Build parent-child tree
  const spanMap = new Map<string, TraceSpan>();
  for (const span of spans) {
    spanMap.set(span.spanID, span);
  }

  const roots: TraceSpan[] = [];
  for (const span of spans) {
    const parentId = span.tags['parentSpanId'] || '';
    // Also check original span data for parentSpanId
    if (parentId && spanMap.has(parentId)) {
      spanMap.get(parentId)!.children.push(span);
    } else {
      roots.push(span);
    }
  }

  // Flatten with depth for rendering
  const result: TraceSpan[] = [];
  function flatten(span: TraceSpan, depth: number) {
    result.push({ ...span, depth });
    span.children.sort((a, b) => a.startTime - b.startTime);
    for (const child of span.children) {
      flatten(child, depth + 1);
    }
  }
  // Sort roots by start time
  roots.sort((a, b) => a.startTime - b.startTime);
  for (const root of roots) {
    flatten(root, 0);
  }

  // If tree building didn't work (no parent refs), just sort flat by time
  if (result.length === 0 && spans.length > 0) {
    return spans.sort((a, b) => a.startTime - b.startTime);
  }

  return result;
}

const formatDuration = (microseconds: number): string => {
  if (microseconds < 1000) return `${Math.round(microseconds)}µs`;
  if (microseconds < 1000000) return `${(microseconds / 1000).toFixed(1)}ms`;
  return `${(microseconds / 1000000).toFixed(2)}s`;
};

// Show user-friendly labels for domain spans
const formatSpanLabel = (span: TraceSpan): string => {
  if (span.operationName === 'trigger.execute') {
    const name = span.tags['trigger.name'] || span.tags['trigger.id'] || '';
    return name ? `Trigger: ${name}` : 'Trigger';
  }
  if (span.operationName === 'step.process') {
    const stepName = span.tags['step.name'] || `Step ${span.tags['step.id'] || '?'}`;
    return stepName;
  }
  // Fallback for non-domain spans
  return `${span.serviceName} · ${span.operationName}`;
};

const SpanRow = ({ span, minTime, maxTime }: { span: TraceSpan; minTime: number; maxTime: number }) => {
  const [expanded, setExpanded] = useState(false);
  const totalDuration = maxTime - minTime || 1;
  const leftPct = ((span.startTime - minTime) / totalDuration) * 100;
  const widthPct = Math.max((span.duration / totalDuration) * 100, 0.5);

  const hasDetails = span.logs.length > 0 || Object.keys(span.tags).length > 0;

  return (
    <>
      <div
        className={`flex items-center hover:bg-slate-50 cursor-pointer border-b border-slate-100 ${span.hasError ? 'bg-red-50/50' : ''}`}
        onClick={() => hasDetails && setExpanded(!expanded)}
      >
        {/* Left: service + operation */}
        <div className="w-1/3 px-3 py-2 flex items-center space-x-1 min-w-0" style={{ paddingLeft: `${12 + span.depth * 16}px` }}>
          {hasDetails ? (
            expanded ? <ChevronDown size={12} className="text-slate-400 flex-shrink-0" /> : <ChevronRight size={12} className="text-slate-400 flex-shrink-0" />
          ) : (
            <span className="w-3 flex-shrink-0" />
          )}
          {span.hasError && <AlertTriangle size={12} className="text-red-500 flex-shrink-0" />}
          <span className="text-xs text-slate-900 truncate">{formatSpanLabel(span)}</span>
        </div>

        {/* Right: timeline bar */}
        <div className="flex-1 px-3 py-2 relative h-8">
          <div
            className={`absolute top-1/2 -translate-y-1/2 h-4 rounded-sm ${span.hasError ? 'bg-red-400' : 'bg-[var(--wf-accent)]'}`}
            style={{ left: `${leftPct}%`, width: `${widthPct}%`, minWidth: '2px' }}
          />
          <span className="absolute right-2 top-1/2 -translate-y-1/2 text-xs text-slate-500">
            {formatDuration(span.duration)}
          </span>
        </div>
      </div>

      {/* Expanded details */}
      {expanded && (
        <div className="bg-slate-50 border-b border-slate-200 px-4 py-3 space-y-2" style={{ paddingLeft: `${28 + span.depth * 16}px` }}>
          {span.logs.length > 0 && (
            <div>
              <p className="text-xs font-semibold text-slate-700 mb-1">Events</p>
              {span.logs.map((log, i) => (
                <div key={i} className="text-xs text-slate-600 ml-2">
                  {log.fields.map((f, j) => (
                    <span key={j} className={f.key === 'exception.message' || f.key === 'name' ? 'font-medium text-red-600' : ''}>
                      {f.key === 'name' ? f.value : `${f.key}=${f.value}`}
                      {j < log.fields.length - 1 ? ' · ' : ''}
                    </span>
                  ))}
                </div>
              ))}
            </div>
          )}
          {Object.keys(span.tags).length > 0 && (
            <div>
              <p className="text-xs font-semibold text-slate-700 mb-1">Attributes</p>
              <div className="grid grid-cols-2 gap-x-4 gap-y-0.5">
                {Object.entries(span.tags).filter(([k]) => !k.startsWith('parentSpan') && !k.startsWith('rpc.') && !k.startsWith('net.') && k !== 'rpc.system').map(([key, value]) => (
                  <div key={key} className="text-xs">
                    <span className="text-slate-500">{key}:</span>{' '}
                    <span className="text-slate-900 font-mono break-all">{value}</span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}
    </>
  );
};

export const TraceViewer = ({ traceId }: TraceViewerProps) => {
  const [allSpans, setAllSpans] = useState<TraceSpan[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [showAllSpans, setShowAllSpans] = useState(false);

  useEffect(() => {
    setLoading(true);
    setError(null);

    apiClient.get<any>(`/traces/${traceId}`)
      .then((data) => {
        const parsed = parseTempoTrace(data);
        setAllSpans(parsed);
        if (parsed.length === 0) {
          setError('No spans found in trace. The trace may not have been flushed to storage yet.');
        }
      })
      .catch((err) => {
        setError(err.message || 'Failed to fetch trace');
      })
      .finally(() => setLoading(false));
  }, [traceId]);

  // Filter to workflow steps only, unless "Show all spans" is toggled
  const domainOps = ['trigger.execute', 'step.process'];
  const stepSpans = allSpans.filter(s => domainOps.some(op => s.operationName === op));
  const spans = showAllSpans ? allSpans : stepSpans;

  const minTime = spans.length > 0 ? Math.min(...spans.map(s => s.startTime)) : 0;
  const maxTime = spans.length > 0 ? Math.max(...spans.map(s => s.startTime + s.duration)) : 0;
  const totalDuration = maxTime - minTime;
  const errorCount = spans.filter(s => s.hasError).length;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div className="flex items-center space-x-2">
          <Activity size={16} className="text-[var(--wf-accent)]" />
          <h3 className="text-base font-semibold text-slate-900">Trace</h3>
          <span className="text-xs font-mono text-slate-500">{traceId.substring(0, 16)}...</span>
          {spans.length > 0 && (
            <>
              <span className="text-xs text-slate-400">·</span>
              <span className="text-xs text-slate-500">{spans.length} spans</span>
              <span className="text-xs text-slate-400">·</span>
              <span className="text-xs text-slate-500">{formatDuration(totalDuration)}</span>
              {errorCount > 0 && (
                <>
                  <span className="text-xs text-slate-400">·</span>
                  <span className="text-xs text-red-600">{errorCount} error{errorCount > 1 ? 's' : ''}</span>
                </>
              )}
            </>
          )}
        </div>
        <div className="flex items-center space-x-3">
          {allSpans.length > stepSpans.length && (
            <button
              onClick={() => setShowAllSpans(!showAllSpans)}
              className={`text-xs px-2 py-1 rounded border transition-colors ${showAllSpans ? 'bg-slate-100 border-slate-300 text-slate-700' : 'border-slate-200 text-slate-500 hover:text-slate-700'}`}
            >
              {showAllSpans ? `Steps only (${stepSpans.length})` : `All spans (${allSpans.length})`}
            </button>
          )}
        </div>
      </div>

      {loading && (
        <div className="flex items-center justify-center py-8">
          <Loader2 size={20} className="animate-spin text-slate-400" />
          <span className="text-sm text-slate-500 ml-2">Loading trace...</span>
        </div>
      )}

      {error && (
        <div className="flex items-center space-x-2 bg-amber-50 border border-amber-200 rounded-lg px-3 py-2">
          <Clock size={14} className="text-amber-600 flex-shrink-0" />
          <p className="text-xs text-amber-700">{error}</p>
        </div>
      )}

      {!loading && spans.length > 0 && (
        <div className="border border-slate-200 rounded-lg overflow-hidden">
          {/* Header */}
          <div className="flex items-center bg-slate-50 border-b border-slate-200">
            <div className="w-1/3 px-3 py-2 text-xs font-semibold text-slate-700">Service / Operation</div>
            <div className="flex-1 px-3 py-2 text-xs font-semibold text-slate-700">Timeline</div>
          </div>
          {/* Span rows */}
          <div className="max-h-[500px] overflow-auto">
            {spans.map((span, i) => (
              <SpanRow key={`${span.spanID}-${i}`} span={span} minTime={minTime} maxTime={maxTime} />
            ))}
          </div>
        </div>
      )}
    </div>
  );
};
