import { useEffect, useCallback, useState } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { useTriggers } from '../hooks/useTriggers';
import { SkeletonDetail } from '../components/loading/SkeletonDetail';
import { ArrowLeft, Play, ToggleLeft, ToggleRight, Trash2, ExternalLink, Copy, Check, Pencil, CopyPlus } from 'lucide-react';
import { Button } from '../components/common';
import { PATHS } from '../routes/paths';
import type { Trigger } from '../types/trigger';

const formatTimestamp = (timestamp: number | string) => {
  if (!timestamp) return '-';
  const ms = typeof timestamp === 'string' ? parseInt(timestamp, 10) : timestamp;
  if (isNaN(ms)) return '-';
  return new Date(ms).toLocaleString();
};

const formatTriggerType = (type: string) => {
  return (type || '').replace('TRIGGER_TYPE_', '') || 'UNKNOWN';
};

const formatTriggerStatus = (status: string) => {
  const normalized = (status || '').replace('TRIGGER_STATUS_', '') || 'UNKNOWN';
  const colors: Record<string, string> = {
    ENABLED: 'bg-green-100 text-green-800 border-green-200',
    DISABLED: 'bg-slate-100 text-slate-600 border-slate-200',
    ERROR: 'bg-red-100 text-red-800 border-red-200',
  };
  return (
    <span className={`inline-flex items-center px-3 py-1 text-xs font-semibold rounded-full border ${colors[normalized] || 'bg-slate-100 text-slate-800 border-slate-200'}`}>
      {normalized}
    </span>
  );
};

const formatExecutionStatus = (status: string) => {
  const normalized = (status || '').replace('EXECUTION_STATUS_', '') || 'UNKNOWN';
  const colors: Record<string, string> = {
    SUCCESS: 'bg-green-100 text-green-800 border-green-200',
    FAILED: 'bg-red-100 text-red-800 border-red-200',
    SKIPPED: 'bg-slate-100 text-slate-600 border-slate-200',
  };
  return (
    <span className={`inline-flex items-center px-2 py-0.5 text-xs font-semibold rounded-full border ${colors[normalized] || 'bg-slate-100 text-slate-800 border-slate-200'}`}>
      {normalized}
    </span>
  );
};

const WEBHOOK_SETUP_HINTS: Record<string, string> = {
  WEBHOOK: 'Use this URL as the webhook endpoint in your external service.',
  SLACK: 'Paste this URL into your Slack app\'s "Event Subscriptions" Request URL field.',
  TELEGRAM: 'Use this URL when calling the Telegram Bot API setWebhook method.',
  INSTAGRAM: 'Paste this URL into your Facebook App\'s webhook callback URL field.',
  SNAPCHAT: 'Use this URL in your Snapchat webhook configuration.',
  WHATSAPP: 'Paste this URL into your Facebook App\'s WhatsApp webhook callback URL field.',
};

const WebhookURLBanner = ({ url, triggerType }: { url: string; triggerType: string }) => {
  const [copied, setCopied] = useState(false);
  const handleCopy = useCallback(() => {
    navigator.clipboard.writeText(url);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  }, [url]);

  return (
    <div className="bg-blue-50 border border-blue-200 rounded-xl p-4">
      <div className="flex items-center justify-between mb-2">
        <h3 className="text-xs font-semibold text-blue-900">Webhook URL</h3>
        <button
          onClick={handleCopy}
          className="flex items-center space-x-1 px-2 py-1 text-xs font-medium text-blue-700 bg-blue-100 hover:bg-blue-200 rounded-md transition-colors"
        >
          {copied ? <Check size={12} /> : <Copy size={12} />}
          <span>{copied ? 'Copied' : 'Copy'}</span>
        </button>
      </div>
      <p className="text-xs font-mono text-blue-800 break-all select-all bg-white/60 rounded px-2 py-1.5 border border-blue-100">{url}</p>
      <p className="mt-2 text-[10px] text-blue-600">{WEBHOOK_SETUP_HINTS[triggerType] || WEBHOOK_SETUP_HINTS.WEBHOOK}</p>
    </div>
  );
};

export const TriggerDetailPage = () => {
  const { triggerId } = useParams<{ triggerId: string }>();
  const navigate = useNavigate();
  const {
    currentTrigger,
    runtimeInfo,
    executions,
    loading,
    getTrigger,
    fetchExecutions,
    enableTrigger,
    disableTrigger,
    deleteTrigger,
    createTrigger,
    manualTrigger,
  } = useTriggers();
  const [expandedErrors, setExpandedErrors] = useState<Record<string, boolean>>({});
  const [duplicating, setDuplicating] = useState(false);
  const [duplicateError, setDuplicateError] = useState<string | null>(null);

  useEffect(() => {
    if (triggerId) {
      getTrigger(triggerId);
      fetchExecutions(triggerId);
    }
  }, [triggerId, getTrigger, fetchExecutions]);

  const handleToggle = useCallback(async () => {
    if (!triggerId || !currentTrigger) return;
    const status = (currentTrigger.status || '').replace('TRIGGER_STATUS_', '');
    try {
      if (status === 'ENABLED') {
        await disableTrigger(triggerId);
      } else {
        await enableTrigger(triggerId);
      }
      await getTrigger(triggerId);
    } catch {
      // error in Redux state
    }
  }, [triggerId, currentTrigger, enableTrigger, disableTrigger, getTrigger]);

  const handleDelete = useCallback(async () => {
    if (!triggerId) return;
    if (!confirm('Are you sure you want to delete this trigger?')) return;
    try {
      await deleteTrigger(triggerId);
      navigate(PATHS.TRIGGERS);
    } catch {
      // error in Redux state
    }
  }, [triggerId, deleteTrigger, navigate]);

  const handleManualTrigger = useCallback(async () => {
    if (!triggerId) return;
    try {
      const workflowId = await manualTrigger(triggerId);
      if (workflowId) {
        navigate(PATHS.WORKFLOW_DETAIL(workflowId));
      }
    } catch {
      // error in Redux state
    }
  }, [triggerId, manualTrigger, navigate]);

  const handleDuplicate = useCallback(async () => {
    if (!currentTrigger) return;
    setDuplicateError(null);
    setDuplicating(true);
    try {
      // Build a clone from the loaded trigger. Strip the original id, clear
      // workflow assignment so the copy lands in the library, force status
      // to DISABLED (the server rejects an enabled trigger with no workflow),
      // and clear any custom url_path (must be unique per org).
      const clone: Partial<Trigger> = {
        ...currentTrigger,
        triggerId: undefined,
        name: `(copy) ${currentTrigger.name || ''}`.trim(),
        workflowCfgId: '',
        status: 'TRIGGER_STATUS_DISABLED',
        ctime: 0,
        mtime: 0,
      };
      if (clone.webhookConfig) clone.webhookConfig = { ...clone.webhookConfig, urlPath: '' };
      if (clone.slackConfig) clone.slackConfig = { ...clone.slackConfig, urlPath: '' };
      if (clone.telegramConfig) clone.telegramConfig = { ...clone.telegramConfig, urlPath: '' };
      if (clone.instagramConfig) clone.instagramConfig = { ...clone.instagramConfig, urlPath: '' };
      if (clone.snapchatConfig) clone.snapchatConfig = { ...clone.snapchatConfig, urlPath: '' };
      if (clone.whatsappConfig) clone.whatsappConfig = { ...clone.whatsappConfig, urlPath: '' };

      const created = await createTrigger(clone);
      navigate(PATHS.TRIGGER_EDIT(created.triggerId));
    } catch (err: any) {
      setDuplicateError(err?.message || 'Failed to duplicate trigger');
    } finally {
      setDuplicating(false);
    }
  }, [currentTrigger, createTrigger, navigate]);

  if (loading && !currentTrigger) {
    return (
      <div className="space-y-6">
        <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(PATHS.TRIGGERS)}>Back to Triggers</Button>
        <SkeletonDetail />
      </div>
    );
  }

  if (!currentTrigger) {
    return (
      <div className="space-y-6">
        <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(PATHS.TRIGGERS)}>Back to Triggers</Button>
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-12 text-center">
          <p className="text-sm text-slate-500">Trigger not found</p>
        </div>
      </div>
    );
  }

  const triggerType = formatTriggerType(currentTrigger.type);
  const status = (currentTrigger.status || '').replace('TRIGGER_STATUS_', '');
  const isEnabled = status === 'ENABLED';
  const canRun = !!currentTrigger.workflowCfgId;
  const webhookUrl = runtimeInfo?.webhook?.webhookUrl || runtimeInfo?.slack?.webhookUrl || '';

  return (
    <div className="space-y-6">
      {/* Back link */}
      <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(PATHS.TRIGGERS)}>Back to Triggers</Button>

      {/* Header */}
      <div className="flex justify-between items-start">
        <div>
          <div className="flex items-center space-x-3">
            <h1 className="text-xl font-bold text-slate-900">{currentTrigger.name}</h1>
            {formatTriggerStatus(currentTrigger.status)}
          </div>
          {currentTrigger.description && (
            <p className="mt-1 text-sm text-slate-500">{currentTrigger.description}</p>
          )}
          <p className="mt-1 text-xs text-slate-400 font-mono">{currentTrigger.triggerId}</p>
        </div>
        <div className="flex items-center space-x-2">
          <Button
            variant="secondary"
            icon={CopyPlus}
            onClick={handleDuplicate}
            loading={duplicating}
            loadingText="Duplicating..."
            disabled={!currentTrigger}
            className="px-3"
            title="Create a copy of this trigger, unassigned, in the library"
          >
            Duplicate
          </Button>
          <Button variant="secondary" icon={Pencil} onClick={() => navigate(PATHS.TRIGGER_EDIT(triggerId!))} className="px-3">Edit</Button>
          <Button
            icon={Play}
            onClick={handleManualTrigger}
            disabled={!canRun}
            className="px-3"
          >
            Manual Trigger
          </Button>
          <button
            onClick={handleToggle}
            disabled={!isEnabled && !canRun}
            className={`flex items-center space-x-2 px-3 py-2 text-xs rounded-lg border font-medium transition-all duration-200 ${
              isEnabled
                ? 'border-amber-300 text-amber-700 hover:bg-amber-50'
                : !canRun
                ? 'border-slate-200 text-slate-300 cursor-not-allowed'
                : 'border-green-300 text-green-700 hover:bg-green-50'
            }`}
            title={!isEnabled && !canRun ? 'Assign a workflow before enabling' : undefined}
          >
            {isEnabled ? <ToggleRight size={14} /> : <ToggleLeft size={14} />}
            <span>{isEnabled ? 'Disable' : 'Enable'}</span>
          </button>
          <Button variant="danger" icon={Trash2} onClick={handleDelete} className="px-3">Delete</Button>
        </div>
      </div>

      {duplicateError && (
        <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
          {duplicateError}
        </div>
      )}

      {/* Info cards */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
        {/* Configuration */}
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
          <h2 className="text-sm font-semibold text-slate-900 mb-4">Configuration</h2>
          <dl className="space-y-3">
            <div className="flex justify-between">
              <dt className="text-xs text-slate-500">Type</dt>
              <dd className="text-xs font-medium text-slate-900">{triggerType}</dd>
            </div>
            {currentTrigger.workflowCfgId && (
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Service Config</dt>
                <dd className="text-xs font-mono text-slate-900">{currentTrigger.workflowCfgId}</dd>
              </div>
            )}
            {currentTrigger.owner && (
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Owner</dt>
                <dd className="text-xs text-slate-900">{currentTrigger.owner}</dd>
              </div>
            )}
            <div className="flex justify-between">
              <dt className="text-xs text-slate-500">Created</dt>
              <dd className="text-xs text-slate-900">{formatTimestamp(currentTrigger.ctime)}</dd>
            </div>
            <div className="flex justify-between">
              <dt className="text-xs text-slate-500">Modified</dt>
              <dd className="text-xs text-slate-900">{formatTimestamp(currentTrigger.mtime)}</dd>
            </div>
            {currentTrigger.tags && currentTrigger.tags.length > 0 && (
              <div className="flex justify-between">
                <dt className="text-xs text-slate-500">Tags</dt>
                <dd className="flex flex-wrap gap-1">
                  {currentTrigger.tags.map((tag) => (
                    <span key={tag} className="px-2 py-0.5 text-xs bg-slate-100 text-slate-700 rounded-full">
                      {tag}
                    </span>
                  ))}
                </dd>
              </div>
            )}
          </dl>
        </div>

        {/* Webhook URL banner — shown for all webhook-based trigger types */}
        {webhookUrl && (
          <WebhookURLBanner url={webhookUrl} triggerType={triggerType} />
        )}

        {/* Type-specific config + runtime info */}
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
          <h2 className="text-sm font-semibold text-slate-900 mb-4">
            {triggerType} Details
          </h2>
          <dl className="space-y-3">
            {triggerType === 'CRON' && currentTrigger.cronConfig && (
              <>
                <div className="flex justify-between">
                  <dt className="text-xs text-slate-500">Expression</dt>
                  <dd className="text-xs font-mono text-slate-900">{currentTrigger.cronConfig.cronExpression}</dd>
                </div>
                {currentTrigger.cronConfig.timezone && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Timezone</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.cronConfig.timezone}</dd>
                  </div>
                )}
                {runtimeInfo?.cron && (
                  <>
                    <div className="flex justify-between">
                      <dt className="text-xs text-slate-500">Next Fire</dt>
                      <dd className="text-xs text-slate-900">{formatTimestamp(runtimeInfo.cron.nextFireTime)}</dd>
                    </div>
                    <div className="flex justify-between">
                      <dt className="text-xs text-slate-500">Last Fire</dt>
                      <dd className="text-xs text-slate-900">{formatTimestamp(runtimeInfo.cron.lastFireTime)}</dd>
                    </div>
                  </>
                )}
              </>
            )}
            {triggerType === 'WEBHOOK' && currentTrigger.webhookConfig && (
              <>
                {currentTrigger.webhookConfig.webhookType && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Webhook Type</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.webhookConfig.webhookType}</dd>
                  </div>
                )}
                {currentTrigger.webhookConfig.eventTypes?.length > 0 && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Events</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.webhookConfig.eventTypes.join(', ')}</dd>
                  </div>
                )}
              </>
            )}
            {triggerType === 'SLACK' && currentTrigger.slackConfig && (
              <>
                {currentTrigger.slackConfig.eventTypes?.length > 0 && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Events</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.slackConfig.eventTypes.join(', ')}</dd>
                  </div>
                )}
                {currentTrigger.slackConfig.channelIds?.length > 0 && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Channels</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.slackConfig.channelIds.join(', ')}</dd>
                  </div>
                )}
                {currentTrigger.slackConfig.botUserId && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Bot User ID</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.slackConfig.botUserId}</dd>
                  </div>
                )}
              </>
            )}
            {triggerType === 'TELEGRAM' && currentTrigger.telegramConfig && (
              <>
                {currentTrigger.telegramConfig.eventTypes?.length > 0 && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Events</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.telegramConfig.eventTypes.join(', ')}</dd>
                  </div>
                )}
                {currentTrigger.telegramConfig.botUserId && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Bot User ID</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.telegramConfig.botUserId}</dd>
                  </div>
                )}
              </>
            )}
            {triggerType === 'INSTAGRAM' && currentTrigger.instagramConfig && (
              <>
                {currentTrigger.instagramConfig.eventTypes?.length > 0 && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Events</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.instagramConfig.eventTypes.join(', ')}</dd>
                  </div>
                )}
                {currentTrigger.instagramConfig.verifyToken && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Verify Token</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.instagramConfig.verifyToken}</dd>
                  </div>
                )}
              </>
            )}
            {triggerType === 'SNAPCHAT' && currentTrigger.snapchatConfig && (
              <>
                {currentTrigger.snapchatConfig.eventTypes?.length > 0 && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Events</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.snapchatConfig.eventTypes.join(', ')}</dd>
                  </div>
                )}
                {currentTrigger.snapchatConfig.snapAppId && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Snap App ID</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.snapchatConfig.snapAppId}</dd>
                  </div>
                )}
              </>
            )}
            {triggerType === 'WHATSAPP' && currentTrigger.whatsappConfig && (
              <>
                {currentTrigger.whatsappConfig.eventTypes?.length > 0 && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Events</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.whatsappConfig.eventTypes.join(', ')}</dd>
                  </div>
                )}
                {currentTrigger.whatsappConfig.verifyToken && (
                  <div className="flex justify-between">
                    <dt className="text-xs text-slate-500">Verify Token</dt>
                    <dd className="text-xs text-slate-900">{currentTrigger.whatsappConfig.verifyToken}</dd>
                  </div>
                )}
              </>
            )}
          </dl>
        </div>
      </div>

      {/* Execution History */}
      <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
        <div className="px-6 py-4 border-b border-slate-200">
          <h2 className="text-sm font-semibold text-slate-900">Execution History</h2>
        </div>
        {executions.length === 0 ? (
          <div className="text-center py-12 text-slate-500">
            <p className="text-sm">No executions yet</p>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="min-w-full divide-y divide-slate-200">
              <thead className="bg-slate-50">
                <tr>
                  <th className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider">Time</th>
                  <th className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider">Status</th>
                  <th className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider">Service</th>
                  <th className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider">Duration</th>
                  <th className="px-6 py-3 text-left text-xs font-semibold text-slate-700 uppercase tracking-wider">Error</th>
                </tr>
              </thead>
              <tbody className="bg-white divide-y divide-slate-200">
                {executions.map((exec) => (
                  <tr key={exec.executionId} className="hover:bg-slate-50">
                    <td className="px-6 py-4 text-xs text-slate-500">{formatTimestamp(exec.executionTime)}</td>
                    <td className="px-6 py-4">{formatExecutionStatus(exec.status)}</td>
                    <td className="px-6 py-4">
                      {exec.workflowId ? (
                        <Link
                          to={PATHS.WORKFLOW_DETAIL(exec.workflowId)}
                          className="text-xs text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-mono flex items-center space-x-1"
                          onClick={(e) => e.stopPropagation()}
                        >
                          <span className="truncate max-w-xs">{exec.workflowId}</span>
                          <ExternalLink size={12} />
                        </Link>
                      ) : (
                        <span className="text-xs text-slate-400">-</span>
                      )}
                    </td>
                    <td className="px-6 py-4 text-xs text-slate-500">
                      {exec.durationMs ? `${exec.durationMs}ms` : '-'}
                    </td>
                    <td className="px-6 py-4">
                      {exec.errorMessage ? (
                        <div
                          className={`text-xs text-red-600 cursor-pointer ${expandedErrors[exec.executionId] ? 'max-w-lg whitespace-pre-wrap break-all' : 'max-w-xs truncate'}`}
                          title={expandedErrors[exec.executionId] ? undefined : 'Click to expand'}
                          onClick={() => setExpandedErrors(prev => ({ ...prev, [exec.executionId]: !prev[exec.executionId] }))}
                        >
                          {exec.errorMessage}
                        </div>
                      ) : null}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
};

export default TriggerDetailPage;
