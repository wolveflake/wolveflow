import { useState, useMemo, useEffect, useCallback } from 'react';
import { useSecrets } from '../hooks/useSecrets';
import { ViewDensityToggle } from '../components/common/ViewDensityToggle';
import { SkeletonCardList } from '../components/loading/SkeletonCard';
import { SecretTable } from '../components/table/SecretTable';
import { RefreshCw, Plus, Search, X, KeyRound } from 'lucide-react';
import { Button, EmptyState, ErrorBanner } from '../components/common';

export const SecretsPage = () => {
  const { secrets, loading, error, fetchSecrets, createSecret, deleteSecret, deleteSecretKey, updateSecretKey, clearError } = useSecrets();

  const [searchQuery, setSearchQuery] = useState('');
  const [showCreateForm, setShowCreateForm] = useState(false);
  const [formName, setFormName] = useState('');
  const [formKey, setFormKey] = useState('');
  const [formValue, setFormValue] = useState('');
  const [creating, setCreating] = useState(false);

  useEffect(() => {
    fetchSecrets();
  }, [fetchSecrets]);

  const handleDelete = useCallback(
    async (name: string) => {
      if (!confirm(`Are you sure you want to delete secret "${name}"?`)) return;
      try {
        await deleteSecret(name);
      } catch {
        // error is in Redux state
      }
    },
    [deleteSecret]
  );

  const handleCreate = useCallback(
    async (e: React.FormEvent) => {
      e.preventDefault();
      if (!formName.trim() || !formKey.trim() || !formValue.trim()) return;
      setCreating(true);
      try {
        await createSecret({ name: formName.trim(), key: formKey.trim(), value: formValue.trim() });
        setShowCreateForm(false);
        setFormName('');
        setFormKey('');
        setFormValue('');
      } catch {
        // error is in Redux state
      } finally {
        setCreating(false);
      }
    },
    [formName, formKey, formValue, createSecret]
  );

  const filteredSecrets = useMemo(() => {
    if (!searchQuery) return secrets;
    return secrets.filter((s) =>
      s.name.toLowerCase().includes(searchQuery.toLowerCase())
    );
  }, [secrets, searchQuery]);

  if (loading && secrets.length === 0) {
    return (
      <div className="space-y-6">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h1 className="wf-text-title font-bold text-slate-900">Secrets</h1>
            <p className="mt-1 max-w-2xl text-sm text-slate-500">Securely store API keys, tokens, and credentials that your processors and triggers need at runtime. Secrets live in Kubernetes and are injected on demand — values are never written to logs or exposed in service output.</p>
          </div>
        </div>
        <SkeletonCardList count={5} />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="wf-text-title font-bold text-slate-900">Secrets</h1>
          <p className="mt-1 max-w-2xl text-sm text-slate-500">Securely store API keys, tokens, and credentials that your processors and triggers need at runtime. Secrets live in Kubernetes and are injected on demand — values are never written to logs or exposed in service output.</p>
        </div>
        <div className="flex flex-wrap items-center gap-2 sm:gap-3">
          <ViewDensityToggle />
          <Button variant="secondary" icon={RefreshCw} onClick={() => fetchSecrets()} title="Refresh" />
          <Button icon={Plus} onClick={() => setShowCreateForm(true)}>Create Secret</Button>
        </div>
      </div>

      {error && <ErrorBanner message={error} onDismiss={clearError} />}

      {showCreateForm && (
        <div className="wf-app-card p-6">
          <div className="flex items-center justify-between mb-4">
            <h3 className="text-base font-semibold text-slate-900">Create Secret</h3>
            <button
              onClick={() => setShowCreateForm(false)}
              className="text-slate-400 hover:text-slate-600"
            >
              <X size={16} />
            </button>
          </div>
          <form onSubmit={handleCreate} className="space-y-4">
            <div className="grid gap-4 md:grid-cols-3">
              <div>
                <label className="mb-1 block text-sm font-medium text-slate-700">Secret Name</label>
                <input
                  type="text"
                  value={formName}
                  onChange={(e) => setFormName(e.target.value)}
                  placeholder="my-api-token"
                  className="h-9 w-full rounded-md border border-slate-300 px-3 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]"
                  required
                />
              </div>
              <div>
                <label className="mb-1 block text-sm font-medium text-slate-700">Key</label>
                <input
                  type="text"
                  value={formKey}
                  onChange={(e) => setFormKey(e.target.value)}
                  placeholder="token"
                  className="h-9 w-full rounded-md border border-slate-300 px-3 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]"
                  required
                />
              </div>
              <div>
                <label className="mb-1 block text-sm font-medium text-slate-700">Value</label>
                <input
                  type="password"
                  value={formValue}
                  onChange={(e) => setFormValue(e.target.value)}
                  placeholder="secret value"
                  className="h-9 w-full rounded-md border border-slate-300 px-3 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]"
                  required
                />
              </div>
            </div>
            <div className="flex justify-end space-x-3">
              <Button variant="secondary" onClick={() => setShowCreateForm(false)} type="button">Cancel</Button>
              <Button type="submit" loading={creating} loadingText="Creating...">Create</Button>
            </div>
          </form>
        </div>
      )}

      {secrets.length === 0 && !showCreateForm ? (
        <EmptyState
          icon={KeyRound}
          title="No secrets yet"
          description="Secrets store API tokens, signing secrets, and other credentials used by processors and triggers."
          actionLabel="Create Your First Secret"
          actionIcon={Plus}
          onAction={() => setShowCreateForm(true)}
        />
      ) : secrets.length > 0 ? (
        <>
          <div className="flex items-center space-x-4">
            <div className="relative flex-1 max-w-md">
              <Search size={14} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                placeholder="Search secrets by name..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="h-9 w-full rounded-md border border-slate-300 pl-9 pr-4 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]"
              />
            </div>
          </div>

          <SecretTable
            secrets={filteredSecrets}
            onDelete={handleDelete}
            onDeleteKey={async (name, key) => { try { await deleteSecretKey(name, key); } catch {} }}
            onUpdateKey={async (name, key, value) => { try { await updateSecretKey({ name, key, value }); } catch {} }}
          />
        </>
      ) : null}
    </div>
  );
};

export default SecretsPage;
