import { useState, useMemo, useEffect, useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { useTriggers } from '../hooks/useTriggers';
import { ViewDensityToggle } from '../components/common/ViewDensityToggle';
import { SkeletonCardList } from '../components/loading/SkeletonCard';
import { TriggerTable } from '../components/table/TriggerTable';
import { RefreshCw, Plus, Search, Clock } from 'lucide-react';
import { Button, EmptyState } from '../components/common';
import { PATHS } from '../routes/paths';

export const TriggersPage = () => {
  const navigate = useNavigate();
  const { triggers, loading, fetchTriggers, enableTrigger, disableTrigger, deleteTrigger } = useTriggers();

  useEffect(() => {
    fetchTriggers();
  }, [fetchTriggers]);

  const handleEnable = useCallback(async (triggerId: string) => {
    try {
      await enableTrigger(triggerId);
    } catch {
      // error is in Redux state
    }
  }, [enableTrigger]);

  const handleDisable = useCallback(async (triggerId: string) => {
    try {
      await disableTrigger(triggerId);
    } catch {
      // error is in Redux state
    }
  }, [disableTrigger]);

  const handleDelete = useCallback(async (triggerId: string) => {
    if (!confirm('Are you sure you want to delete this trigger?')) return;
    try {
      await deleteTrigger(triggerId);
    } catch {
      // error is in Redux state
    }
  }, [deleteTrigger]);

  const [searchQuery, setSearchQuery] = useState('');
  const [typeFilter, setTypeFilter] = useState('all');

  const filteredTriggers = useMemo(() => {
    return triggers.filter((trigger) => {
      const matchesSearch =
        searchQuery === '' ||
        trigger.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        trigger.triggerId.toLowerCase().includes(searchQuery.toLowerCase());

      const triggerType = (trigger.type || '').replace('TRIGGER_TYPE_', '');
      const matchesType =
        typeFilter === 'all' ||
        triggerType.toLowerCase() === typeFilter.toLowerCase();

      return matchesSearch && matchesType;
    });
  }, [triggers, searchQuery, typeFilter]);

  if (loading && triggers.length === 0) {
    return (
      <div className="space-y-6">
        <div className="flex flex-col gap-3 sm:flex-row sm:justify-between sm:items-center">
          <div>
            <h1 className="wf-text-title font-bold text-slate-900">Triggers</h1>
            <p className="mt-1 max-w-2xl text-sm text-slate-500">Triggers start services automatically in response to events — schedules, webhooks, messages from connected services, or external signals. Attach one to a service to keep it running without manual intervention.</p>
          </div>
        </div>
        <SkeletonCardList count={5} />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:justify-between sm:items-center">
        <div>
          <h1 className="wf-text-title font-bold text-slate-900">Triggers</h1>
          <p className="mt-1 max-w-2xl text-sm text-slate-500">Triggers start services automatically in response to events — schedules, webhooks, messages from connected services, or external signals. Attach one to a service to keep it running without manual intervention.</p>
        </div>
        <div className="flex flex-shrink-0 items-center space-x-3 whitespace-nowrap">
          <ViewDensityToggle />
          <Button variant="secondary" icon={RefreshCw} onClick={() => fetchTriggers()} title="Refresh" className="px-3" />
          <Button icon={Plus} onClick={() => navigate(PATHS.TRIGGERS_NEW)}>New Trigger</Button>
        </div>
      </div>

      {triggers.length === 0 ? (
        <EmptyState
          icon={Clock}
          title="No triggers yet"
          description="Triggers automate service execution based on schedules, webhooks, or Slack events."
          actionLabel="Create Your First Trigger"
          actionIcon={Plus}
          onAction={() => navigate(PATHS.TRIGGERS_NEW)}
        />
      ) : (
        <>
          {/* Search and filter bar */}
          <div className="flex items-center space-x-4">
            <div className="relative flex-1 max-w-md">
              <Search size={14} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                placeholder="Search triggers..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="w-full pl-9 pr-4 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
              />
            </div>
            <select
              value={typeFilter}
              onChange={(e) => setTypeFilter(e.target.value)}
              className="px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none bg-white"
            >
              <option value="all">All Types</option>
              <option value="cron">Cron</option>
              <option value="webhook">Webhook</option>
              <option value="slack">Slack</option>
              <option value="telegram">Telegram</option>
              <option value="instagram">Instagram</option>
              <option value="snapchat">Snapchat</option>
              <option value="whatsapp">WhatsApp</option>
            </select>
          </div>

          <TriggerTable
            triggers={filteredTriggers}
            onEnable={handleEnable}
            onDisable={handleDisable}
            onDelete={handleDelete}
          />
        </>
      )}
    </div>
  );
};

export default TriggersPage;
