import { useEffect, useMemo, useState } from 'react';
import { X, Plus, Loader2, ExternalLink } from 'lucide-react';
import { triggersAPI } from '../../api/triggers';
import type { Trigger } from '../../types/trigger';

interface AttachTriggerMenuProps {
  workflowCfgId: string;
  alreadyAttachedIds: Set<string>;
  onAttach: (trigger: Trigger) => Promise<void> | void;
  onCreateNew: () => void;
  onClose: () => void;
}

const TYPE_LABEL: Record<string, string> = {
  TRIGGER_TYPE_CRON: 'Cron',
  TRIGGER_TYPE_WEBHOOK: 'Webhook',
  TRIGGER_TYPE_SLACK: 'Slack',
  TRIGGER_TYPE_TELEGRAM: 'Telegram',
  TRIGGER_TYPE_INSTAGRAM: 'Instagram',
  TRIGGER_TYPE_SNAPCHAT: 'Snapchat',
  TRIGGER_TYPE_WHATSAPP: 'WhatsApp',
};

export const AttachTriggerMenu = ({
  alreadyAttachedIds,
  onAttach,
  onCreateNew,
  onClose,
}: AttachTriggerMenuProps) => {
  const [allTriggers, setAllTriggers] = useState<Trigger[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [attachingId, setAttachingId] = useState<string | null>(null);
  const [query, setQuery] = useState('');

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    triggersAPI
      .list()
      .then((res) => {
        if (cancelled) return;
        setAllTriggers(res.triggers);
      })
      .catch((err) => {
        if (!cancelled) setError(err?.message || 'Failed to load triggers');
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const available = useMemo(() => {
    const q = query.trim().toLowerCase();
    return allTriggers
      .filter((t) => !t.workflowCfgId && !alreadyAttachedIds.has(t.triggerId))
      .filter((t) => !q || t.name.toLowerCase().includes(q) || (TYPE_LABEL[t.type] || '').toLowerCase().includes(q));
  }, [allTriggers, alreadyAttachedIds, query]);

  const handleAttach = async (trigger: Trigger) => {
    setAttachingId(trigger.triggerId);
    try {
      await onAttach(trigger);
    } finally {
      setAttachingId(null);
    }
  };

  return (
    <div className="fixed inset-0 z-40 flex items-center justify-center bg-slate-900/30">
      <div className="w-[440px] max-w-full bg-white rounded-xl shadow-xl border border-slate-200 overflow-hidden">
        <div className="flex items-center justify-between px-4 py-3 border-b border-slate-200">
          <div>
            <h2 className="text-sm font-semibold text-slate-900">Attach a trigger</h2>
            <p className="text-[10px] text-slate-500">Pick an existing unassigned trigger or create a new one.</p>
          </div>
          <button
            type="button"
            className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100"
            onClick={onClose}
            aria-label="Close"
          >
            <X size={16} />
          </button>
        </div>

        <div className="px-4 py-3">
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search triggers..."
            className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
          />
        </div>

        <div className="max-h-[320px] overflow-y-auto px-2 pb-2">
          {loading ? (
            <div className="flex items-center justify-center py-8 text-slate-500">
              <Loader2 className="animate-spin" size={16} />
            </div>
          ) : error ? (
            <div className="px-2 py-3 text-xs text-red-700">{error}</div>
          ) : available.length === 0 ? (
            <div className="px-2 py-6 text-center text-xs text-slate-500">
              No unassigned triggers found.
              <br />
              Create one below.
            </div>
          ) : (
            <ul className="space-y-1">
              {available.map((trigger) => (
                <li key={trigger.triggerId}>
                  <button
                    type="button"
                    onClick={() => handleAttach(trigger)}
                    disabled={attachingId !== null}
                    className="w-full text-left px-3 py-2 rounded-md hover:bg-slate-50 transition-colors flex items-center justify-between gap-2 disabled:opacity-50"
                  >
                    <div className="min-w-0">
                      <div className="text-xs font-medium text-slate-900 truncate">
                        {trigger.name || '(unnamed)'}
                      </div>
                      <div className="text-[10px] text-slate-500 truncate">
                        {TYPE_LABEL[trigger.type] || trigger.type}
                      </div>
                    </div>
                    {attachingId === trigger.triggerId ? (
                      <Loader2 className="animate-spin" size={12} />
                    ) : (
                      <span className="text-[10px] font-medium text-[var(--wf-accent-strong)]">Attach</span>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="border-t border-slate-200 px-4 py-3 flex items-center justify-between bg-slate-50">
          <button
            type="button"
            onClick={onCreateNew}
            className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--wf-accent-strong)] hover:underline"
          >
            <Plus size={12} /> Create new trigger
            <ExternalLink size={11} className="opacity-60" />
          </button>
          <button
            type="button"
            onClick={onClose}
            className="text-xs text-slate-600 hover:text-slate-900"
          >
            Cancel
          </button>
        </div>
      </div>
    </div>
  );
};

export default AttachTriggerMenu;
