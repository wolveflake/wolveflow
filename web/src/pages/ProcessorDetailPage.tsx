import { useEffect, useCallback, useState } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import { useProcessors } from '../hooks/useProcessors';
import { SkeletonDetail } from '../components/loading/SkeletonDetail';
import { ArrowLeft, Pencil, Trash2 } from 'lucide-react';
import { Button, ErrorBanner } from '../components/common';
import { ProcessorAccess } from '../components/common/ProcessorAccess';
import { PATHS } from '../routes/paths';
import type { Processor, FieldSchema } from '../types/processor';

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

const formatProcessorTypeBadge = (processor: Processor) => {
  const type = getProcessorType(processor);
  const colors: Record<string, string> = {
    HTTP: 'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    DELAYED: 'bg-amber-100 text-amber-800 border-amber-200',
    APPROVAL: 'bg-[var(--wf-success-bg)] text-[var(--wf-success-text)] border-[var(--wf-success-border)]',
    CHATGPT: 'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    SLACK: 'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    TELEGRAM: 'bg-[var(--wf-primary-soft-bg)] text-[var(--wf-primary-soft-text)] border-[var(--wf-primary-soft-border)]',
    AI_ROUTER: 'bg-cyan-100 text-cyan-800 border-cyan-200',
  };
  return (
    <span className={`inline-flex items-center px-3 py-1 text-xs font-semibold rounded-full border ${colors[type] || 'bg-slate-100 text-slate-800 border-slate-200'}`}>
      {type}
    </span>
  );
};

const SchemaTable = ({ title, schema }: { title: string; schema?: Record<string, FieldSchema> }) => {
  const entries = schema ? Object.entries(schema) : [];
  return (
    <div>
      <h3 className="text-xs font-semibold text-slate-700 mb-2">{title}</h3>
      {entries.length === 0 ? (
        <p className="text-[10px] text-slate-400 italic">No schema defined</p>
      ) : (
        <table className="min-w-full divide-y divide-slate-200">
          <thead className="bg-slate-50">
            <tr>
              <th className="px-4 py-2 text-left text-[10px] font-semibold text-slate-600 uppercase tracking-wider">Field</th>
              <th className="px-4 py-2 text-left text-[10px] font-semibold text-slate-600 uppercase tracking-wider">Type</th>
              <th className="px-4 py-2 text-left text-[10px] font-semibold text-slate-600 uppercase tracking-wider">Required</th>
              <th className="px-4 py-2 text-left text-[10px] font-semibold text-slate-600 uppercase tracking-wider">Description</th>
            </tr>
          </thead>
          <tbody className="bg-white divide-y divide-slate-100">
            {entries.map(([name, field]) => (
              <tr key={name}>
                <td className="px-4 py-2 text-xs font-mono text-slate-900">{name}</td>
                <td className="px-4 py-2 text-xs text-slate-600">{field.type}</td>
                <td className="px-4 py-2 text-xs text-slate-600">{field.required ? 'Yes' : 'No'}</td>
                <td className="px-4 py-2 text-xs text-slate-500">{field.description || '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
};

export const ProcessorDetailPage = () => {
  const { processorId } = useParams<{ processorId: string }>();
  const navigate = useNavigate();
  const { currentProcessor, loading, error, getProcessor, deleteProcessor, clearError } = useProcessors();
  const [renderedAt] = useState(() => Date.now());

  useEffect(() => {
    if (processorId) {
      getProcessor(processorId);
    }
  }, [processorId, getProcessor]);

  const handleDelete = useCallback(async () => {
    if (!processorId) return;
    if (!confirm('Are you sure you want to delete this processor?')) return;
    try {
      await deleteProcessor(processorId);
      navigate(PATHS.PROCESSORS);
    } catch {
      // error in Redux state
    }
  }, [processorId, deleteProcessor, navigate]);

  if (loading && !currentProcessor) {
    return (
      <div className="space-y-6">
        <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(PATHS.PROCESSORS)}>Back to Processors</Button>
        <SkeletonDetail />
      </div>
    );
  }

  if (!currentProcessor) {
    return (
      <div className="space-y-6">
        <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(PATHS.PROCESSORS)}>Back to Processors</Button>
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-12 text-center">
          <p className="text-sm text-slate-500">Processor not found</p>
        </div>
      </div>
    );
  }

  const processorType = getProcessorType(currentProcessor);

  return (
    <div className="space-y-6">
      {/* Back link */}
      <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(PATHS.PROCESSORS)}>Back to Processors</Button>

      {/* Header */}
      <div className="flex justify-between items-start">
        <div>
          <div className="flex items-center space-x-3">
            <h1 className="text-xl font-bold text-slate-900 font-mono">{currentProcessor.id}</h1>
            {formatProcessorTypeBadge(currentProcessor)}
          </div>
        </div>
        <div className="flex items-center space-x-2">
          <Button variant="secondary" icon={Pencil} onClick={() => navigate(PATHS.PROCESSOR_EDIT(processorId!))} className="px-3">Edit</Button>
          <Button variant="danger" icon={Trash2} onClick={handleDelete} className="px-3">Delete</Button>
        </div>
      </div>

      {error && <ErrorBanner message={error} onDismiss={clearError} />}

      {/* Two columns on wide screens: what the processor IS on the left, who
          may call it on the right. They are separate concerns — one is edited by
          the owning team, the other is governance — and stacking them buried
          Access below the schema. Collapses to one column under xl, where a
          sidebar would be too narrow to be worth the split. */}
      <div className="grid grid-cols-1 items-start gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
      <div className="space-y-6">

      {/* Configuration card */}
      <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
        <h2 className="text-sm font-semibold text-slate-900 mb-4">{processorType} Configuration</h2>
        <dl className="space-y-3">
          <div className="flex justify-between">
            <dt className="text-xs text-slate-500">ID</dt>
            <dd className="text-xs font-mono text-slate-900">{currentProcessor.id}</dd>
          </div>
          <div className="flex justify-between">
            <dt className="text-xs text-slate-500">Domain</dt>
            <dd className="text-xs font-mono text-slate-900">
              {currentProcessor.domain?.trim() || 'default'}
            </dd>
          </div>
          <div className="flex justify-between">
            <dt className="text-xs text-slate-500">Type</dt>
            <dd className="text-xs font-medium text-slate-900">{processorType}</dd>
          </div>

          {currentProcessor.http && (
            <>
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Max Retries</dt>
                <dd className="text-xs text-slate-900">{currentProcessor.http.maxRetries || 0}</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Max Execution Time</dt>
                <dd className="text-xs text-slate-900">{currentProcessor.http.maxExecutionTimeMs || 0}ms</dd>
              </div>
            </>
          )}

          {currentProcessor.integration && (
            <>
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Integration</dt>
                <dd className="text-xs font-mono text-slate-900">{currentProcessor.integration.integration}</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Operation</dt>
                <dd className="text-xs font-mono text-slate-900">{currentProcessor.integration.operation}</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Max Retries</dt>
                <dd className="text-xs text-slate-900">{currentProcessor.integration.maxRetries || 0}</dd>
              </div>
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Max Execution Time</dt>
                <dd className="text-xs text-slate-900">{currentProcessor.integration.maxExecutionTimeMs || 0}ms</dd>
              </div>
              {currentProcessor.configurationValues?.expires_at_ms && (
                <div className="flex justify-between">
                  <dt className="text-xs text-slate-500">Token Expires</dt>
                  <dd className="text-xs text-slate-900">
                    {(() => {
                      const exp = Number(currentProcessor.configurationValues.expires_at_ms);
                      if (!exp) return '—';
                      const diffMs = exp - renderedAt;
                      if (diffMs <= 0) return <span className="text-red-600 font-medium">expired</span>;
                      const mins = Math.floor(diffMs / 60000);
                      if (mins < 60) return `in ${mins}m`;
                      const hours = Math.floor(mins / 60);
                      if (hours < 24) return `in ${hours}h ${mins % 60}m`;
                      const days = Math.floor(hours / 24);
                      return `in ${days}d ${hours % 24}h`;
                    })()}
                  </dd>
                </div>
              )}
            </>
          )}

          {currentProcessor.delayed && (
            <div className="flex justify-between">
              <dt className="text-xs text-slate-500">Duration</dt>
              <dd className="text-xs text-slate-900">{currentProcessor.delayed.durationMs}ms</dd>
            </div>
          )}

          {currentProcessor.approval && (
            <div>
              <p className="text-xs text-slate-400 italic">No additional configuration for approval processors</p>
            </div>
          )}
        </dl>
      </div>

      {/* Processor URL table for HTTP processors */}
      {currentProcessor.http && currentProcessor.http.lambdas && currentProcessor.http.lambdas.length > 0 && (
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
          <div className="px-6 py-4 border-b border-slate-200">
            <h2 className="text-sm font-semibold text-slate-900">Processor URL</h2>
          </div>
          <div className="overflow-x-auto">
            <table className="min-w-full divide-y divide-slate-200">
              <thead className="bg-slate-50">
                <tr>
                  <th className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider">URL</th>
                  <th className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider">Weight</th>
                </tr>
              </thead>
              <tbody className="bg-white divide-y divide-slate-200">
                {currentProcessor.http.lambdas.map((lambda, index) => (
                  <tr key={index} className="hover:bg-slate-50">
                    <td className="px-6 py-4 text-xs font-mono text-slate-900">{lambda.url}</td>
                    <td className="px-6 py-4 text-xs text-slate-600">{lambda.weight || 100}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
      {/* Configuration card */}
      {currentProcessor.configuration && Object.keys(currentProcessor.configuration).length > 0 && (
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6 space-y-6">
          <h2 className="text-sm font-semibold text-slate-900">Configuration</h2>
          <SchemaTable title="Configuration Schema" schema={currentProcessor.configuration} />
          {currentProcessor.configurationValues && Object.keys(currentProcessor.configurationValues).length > 0 && (
            <div>
              <h3 className="text-xs font-semibold text-slate-700 mb-2">Configuration Values</h3>
              <table className="min-w-full divide-y divide-slate-200">
                <thead className="bg-slate-50">
                  <tr>
                    <th className="px-4 py-2 text-left text-[10px] font-semibold text-slate-600 uppercase tracking-wider">Field</th>
                    <th className="px-4 py-2 text-left text-[10px] font-semibold text-slate-600 uppercase tracking-wider">Value</th>
                  </tr>
                </thead>
                <tbody className="bg-white divide-y divide-slate-100">
                  {Object.entries(currentProcessor.configurationValues).map(([name, value]) => {
                    const fieldSchema = currentProcessor.configuration?.[name];
                    const isSecret = fieldSchema?.type === 'secret';
                    return (
                      <tr key={name}>
                        <td className="px-4 py-2 text-xs font-mono text-slate-900">{name}</td>
                        <td className="px-4 py-2 text-xs text-slate-600">
                          {isSecret
                            ? '\u2022\u2022\u2022\u2022\u2022'
                            : typeof value === 'object' && value !== null
                            ? <pre className="whitespace-pre-wrap font-mono text-[10px]">{JSON.stringify(value, null, 2)}</pre>
                            : String(value)}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {/* Schema card */}
      <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6 space-y-6">
        <h2 className="text-sm font-semibold text-slate-900">Schema</h2>
        <SchemaTable title="Input Schema" schema={currentProcessor.inputSchema} />
        <SchemaTable title="Output Schema" schema={currentProcessor.outputSchema} />
      </div>

      {/* Documentation */}
      {currentProcessor.documentation && (
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
          <h2 className="text-sm font-semibold text-slate-900 mb-2">Documentation</h2>
          <p className="text-xs text-slate-600 whitespace-pre-wrap">{currentProcessor.documentation}</p>
        </div>
      )}

      </div>

        {/* Governance sidebar. Sticky so it stays in view while reading a long
            schema — who may call this is judged against the definition, not
            after it. Renders nothing until a second team owns a domain, and the
            grid collapses to a single column when it does. */}
        <aside className="xl:sticky xl:top-6">
          <ProcessorAccess processorId={currentProcessor.id} domain={currentProcessor.domain} />
        </aside>
      </div>
    </div>
  );
};

export default ProcessorDetailPage;
