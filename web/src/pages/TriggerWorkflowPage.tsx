import { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import Editor from '@monaco-editor/react';
import { FolderOpen, Hammer, Layers, Search, ChevronDown, Zap } from 'lucide-react';
import { Button, ErrorBanner } from '../components/common';
import { useTheme } from '../contexts/ThemeContext';
import { useWorkflows } from '../hooks';
import { useConfigurations } from '../hooks/useConfigurations';
import { WorkflowEditor } from '../components/workflow/WorkflowEditor';
import { WorkPoolForm } from '../components/workpool';
import { createWorkPoolTriggerRequest, type WorkPoolConfig } from '../utils/workPoolUtils';
import { Breadcrumbs } from '../components/navigation/Breadcrumbs';
import type { TriggerWorkflowResponse } from '../types';
import type { WorkflowConfiguration } from '../types/configuration';
import { PATHS } from '../routes/paths';

type TriggerTab = 'saved' | 'builder' | 'workpool';

const tabs: { id: TriggerTab; label: string; icon: typeof FolderOpen; description: string }[] = [
  { id: 'saved', label: 'From Saved', icon: FolderOpen, description: 'Select an existing saved workflow' },
  { id: 'builder', label: 'Visual Builder', icon: Hammer, description: 'Build a workflow visually and run it' },
  { id: 'workpool', label: 'Work Pool', icon: Layers, description: 'Scale effortlessly with parallel shards' },
];

const defaultEntrypoint = `{
  "message": "Hello workflow!"
}`;

export const TriggerWorkflowPage = () => {
  const { resolvedTheme } = useTheme();
  const navigate = useNavigate();
  const { triggerWorkflow, loading: triggerLoading, error: triggerError } = useWorkflows();
  const { configurations, loading: configsLoading, fetchConfigurations } = useConfigurations();

  const [activeTab, setActiveTab] = useState<TriggerTab>('saved');
  const [triggeredWorkflowId, setTriggeredWorkflowId] = useState<string | null>(null);
  const [jsonError, setJsonError] = useState<string | null>(null);

  // Entrypoint state (shared between saved + builder tabs)
  const [entrypointJson, setEntrypointJson] = useState(defaultEntrypoint);

  // "From Saved" state
  const [selectedConfigId, setSelectedConfigId] = useState<string | null>(null);
  const [configSearch, setConfigSearch] = useState('');
  const [configDropdownOpen, setConfigDropdownOpen] = useState(false);
  const configComboboxRef = useRef<HTMLDivElement>(null);

  // "Visual Builder" state
  const builtConfigRef = useRef<WorkflowConfiguration | null>(null);

  useEffect(() => {
    fetchConfigurations();
  }, [fetchConfigurations]);

  // Close config dropdown on click outside
  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (configComboboxRef.current && !configComboboxRef.current.contains(e.target as Node)) {
        setConfigDropdownOpen(false);
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  const filteredConfigs = useMemo(() => {
    if (!configSearch.trim()) return configurations;
    const q = configSearch.toLowerCase();
    return configurations.filter(
      (c) => c.name.toLowerCase().includes(q) || (c.id || '').toLowerCase().includes(q) || (c.description || '').toLowerCase().includes(q)
    );
  }, [configurations, configSearch]);

  const selectedConfig = useMemo(
    () => configurations.find((c) => c.id === selectedConfigId) ?? null,
    [configurations, selectedConfigId]
  );

  const handleConfigSelect = useCallback((id: string) => {
    setSelectedConfigId(id);
    setConfigSearch('');
    setConfigDropdownOpen(false);
  }, []);

  const handleBuilderChange = useCallback((config: WorkflowConfiguration | null) => {
    builtConfigRef.current = config;
  }, []);

  const handleEntrypointChange = useCallback((value: string | undefined) => {
    setEntrypointJson(value || '{}');
    setJsonError(null);
  }, []);

  const parseEntrypoint = useCallback((): Record<string, any> | null => {
    try {
      const parsed = JSON.parse(entrypointJson);
      if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
        setJsonError('Entrypoint must be a JSON object');
        return null;
      }
      setJsonError(null);
      return parsed;
    } catch (err) {
      setJsonError(`Invalid JSON: ${(err as Error).message}`);
      return null;
    }
  }, [entrypointJson]);

  const handleTriggerSuccess = useCallback((result: TriggerWorkflowResponse) => {
    setTriggeredWorkflowId(result.workflowId);
    setTimeout(() => {
      navigate(PATHS.WORKFLOW_DETAIL(result.workflowId));
    }, 2000);
  }, [navigate]);

  const handleSavedSubmit = useCallback(async () => {
    if (!selectedConfigId) {
      setJsonError('Select a workflow first');
      return;
    }
    const entrypoint = parseEntrypoint();
    if (!entrypoint) return;

    try {
      const result = (await triggerWorkflow({
        workflow_cfg_id: selectedConfigId,
        entrypoint,
      })) as TriggerWorkflowResponse;
      handleTriggerSuccess(result);
    } catch (err) {
      console.error('Failed to trigger workflow:', err);
    }
  }, [selectedConfigId, parseEntrypoint, triggerWorkflow, handleTriggerSuccess]);

  const handleBuilderSubmit = useCallback(async () => {
    const config = builtConfigRef.current;
    if (!config) {
      setJsonError('Build a valid workflow first');
      return;
    }
    if (!config.name) {
      setJsonError('Workflow must have a name');
      return;
    }
    if (!config.steps || config.steps.length === 0) {
      setJsonError('Workflow must have at least one step');
      return;
    }
    const entrypoint = parseEntrypoint();
    if (!entrypoint) return;

    try {
      const result = (await triggerWorkflow({
        workflow_cfg: config,
        entrypoint,
      })) as TriggerWorkflowResponse;
      handleTriggerSuccess(result);
    } catch (err) {
      console.error('Failed to trigger workflow:', err);
    }
  }, [parseEntrypoint, triggerWorkflow, handleTriggerSuccess]);

  const handleWorkPoolSubmit = useCallback(async (config: WorkPoolConfig) => {
    try {
      const request = createWorkPoolTriggerRequest(config);
      const result = (await triggerWorkflow(request)) as TriggerWorkflowResponse;
      handleTriggerSuccess(result);
    } catch (err) {
      console.error('Failed to trigger work pool:', err);
    }
  }, [triggerWorkflow, handleTriggerSuccess]);

  const resetForm = useCallback(() => {
    setTriggeredWorkflowId(null);
    setJsonError(null);
  }, []);

  const error = triggerError || jsonError;

  return (
    <div className="space-y-6">
      <Breadcrumbs items={[{ label: 'Execute Workflow' }]} />

      <div>
        <h1 className="text-xl font-bold text-slate-900">Run Service</h1>
        <p className="mt-1 text-xs text-slate-500">
          Start a new service from a saved template, build one visually, or use Work Pool for parallel processing
        </p>
      </div>

      {/* Tabs */}
      <div className="border-b border-slate-200">
        <nav className="flex space-x-4">
          {tabs.map((tab) => {
            const Icon = tab.icon;
            const isActive = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                onClick={() => {
                  setActiveTab(tab.id);
                  resetForm();
                }}
                className={`flex items-center space-x-2 px-4 py-3 text-sm font-medium border-b-2 transition-all duration-200 ${
                  isActive
                    ? 'border-[var(--wf-accent)] text-[var(--wf-accent)]'
                    : 'border-transparent text-slate-500 hover:text-slate-700 hover:border-slate-300'
                }`}
              >
                <Icon size={16} />
                <span>{tab.label}</span>
              </button>
            );
          })}
        </nav>
      </div>

      {triggeredWorkflowId ? (
        <div className="bg-white rounded-xl shadow-sm border border-green-200 p-4">
          <div className="flex">
            <div className="flex-shrink-0">
              <svg className="h-4 w-4 text-green-500" viewBox="0 0 20 20" fill="currentColor">
                <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zm3.707-9.293a1 1 0 00-1.414-1.414L9 10.586 7.707 9.293a1 1 0 00-1.414 1.414l2 2a1 1 0 001.414 0l4-4z" clipRule="evenodd" />
              </svg>
            </div>
            <div className="ml-3">
              <h3 className="text-xs font-semibold text-green-800">Service triggered successfully!</h3>
              <div className="mt-1 text-xs text-green-700">
                <p>Workflow ID: {triggeredWorkflowId}</p>
                <p className="mt-1">Redirecting to service detail page...</p>
              </div>
            </div>
          </div>
        </div>
      ) : (
        <>
          {/* From Saved Tab */}
          {activeTab === 'saved' && (
            <div className="space-y-6">
              {/* Config selector */}
              <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6 relative z-20">
                <h3 className="text-sm font-semibold text-slate-900 mb-1">Select Service</h3>
                <p className="text-xs text-slate-500 mb-4">Choose a saved service to run</p>

                <div ref={configComboboxRef} className="relative w-full max-w-md">
                  {!configDropdownOpen ? (
                    <div
                      className="flex items-center justify-between w-full px-3 py-2 text-xs border border-slate-300 rounded-lg cursor-pointer hover:border-slate-400"
                      onClick={() => setConfigDropdownOpen(true)}
                    >
                      <div className="truncate">
                        {selectedConfig ? (
                          <>
                            <span className="text-slate-900 font-medium">{selectedConfig.name}</span>
                            {selectedConfig.description && (
                              <span className="text-slate-400 ml-2">{selectedConfig.description}</span>
                            )}
                          </>
                        ) : (
                          <span className="text-slate-400">Select a service...</span>
                        )}
                      </div>
                      <ChevronDown size={12} className="text-slate-400 flex-shrink-0 ml-2" />
                    </div>
                  ) : (
                    <div className="relative">
                      <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                      <input
                        type="text"
                        value={configSearch}
                        onChange={(e) => setConfigSearch(e.target.value)}
                        placeholder="Search services..."
                        className="w-full px-3 py-2 pl-8 pr-8 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                        autoComplete="off"
                        autoFocus
                      />
                      <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
                    </div>
                  )}
                  {configDropdownOpen && (
                    <div className="absolute z-30 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                      {configsLoading ? (
                        <div className="px-3 py-4 text-center">
                          <p className="text-[10px] text-slate-400">Loading...</p>
                        </div>
                      ) : filteredConfigs.length > 0 ? (
                        filteredConfigs.map((cfg) => (
                          <button
                            key={cfg.id}
                            type="button"
                            onClick={() => handleConfigSelect(cfg.id!)}
                            className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${cfg.id === selectedConfigId ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
                          >
                            <div className="text-xs font-medium text-slate-900">{cfg.name}</div>
                            <div className="text-[10px] text-slate-400 truncate">
                              {cfg.description || `${cfg.steps?.length || 0} steps`}
                            </div>
                          </button>
                        ))
                      ) : (
                        <div className="px-3 py-4 text-center">
                          <p className="text-[10px] text-slate-400">No services found</p>
                        </div>
                      )}
                    </div>
                  )}
                </div>

                {/* Selected config summary */}
                {selectedConfig && (
                  <div className="mt-4 p-3 bg-slate-50 rounded-lg border border-slate-200">
                    <div className="flex items-center justify-between">
                      <div>
                        <p className="text-xs font-medium text-slate-900">{selectedConfig.name}</p>
                        {selectedConfig.description && (
                          <p className="text-[10px] text-slate-500 mt-0.5">{selectedConfig.description}</p>
                        )}
                      </div>
                      <span className="px-2 py-0.5 rounded-full text-[10px] font-medium bg-slate-200 text-slate-700">
                        {selectedConfig.steps?.length || 0} steps
                      </span>
                    </div>
                  </div>
                )}
              </div>

              {/* Entrypoint */}
              <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
                <h3 className="text-sm font-semibold text-slate-900 mb-1">Entrypoint Payload</h3>
                <p className="text-xs text-slate-500 mb-4">JSON object passed as the initial input to the service</p>
                <div className="border border-slate-300 rounded-md overflow-hidden">
                  <Editor
                    height="200px"
                    defaultLanguage="json"
                    value={entrypointJson}
                    onChange={handleEntrypointChange}
                    options={{
                      minimap: { enabled: false },
                      fontSize: 12,
                      lineNumbers: 'on',
                      scrollBeyondLastLine: false,
                      automaticLayout: true,
                      tabSize: 2,
                    }}
                    theme={resolvedTheme === 'dark' ? 'vs-dark' : 'vs-light'}
                  />
                </div>
              </div>

              {error && <ErrorBanner message={error} />}

              <div className="flex justify-end space-x-3">
                <Button variant="secondary" type="button" onClick={() => navigate(PATHS.APP)}>Cancel</Button>
                <Button icon={Zap} onClick={handleSavedSubmit} loading={triggerLoading} loadingText="Executing...">
                  Execute
                </Button>
              </div>
            </div>
          )}

          {/* Visual Builder Tab */}
          {activeTab === 'builder' && (
            <div className="space-y-6">
              <WorkflowEditor
                showTemplates={true}
                showMetadataId={false}
                showTriggers={false}
                onChange={handleBuilderChange}
              />

              {/* Entrypoint */}
              <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
                <h3 className="text-sm font-semibold text-slate-900 mb-1">Entrypoint Payload</h3>
                <p className="text-xs text-slate-500 mb-4">JSON object passed as the initial input to the service</p>
                <div className="border border-slate-300 rounded-md overflow-hidden">
                  <Editor
                    height="200px"
                    defaultLanguage="json"
                    value={entrypointJson}
                    onChange={handleEntrypointChange}
                    options={{
                      minimap: { enabled: false },
                      fontSize: 12,
                      lineNumbers: 'on',
                      scrollBeyondLastLine: false,
                      automaticLayout: true,
                      tabSize: 2,
                    }}
                    theme={resolvedTheme === 'dark' ? 'vs-dark' : 'vs-light'}
                  />
                </div>
              </div>

              {error && <ErrorBanner message={error} />}

              <div className="flex justify-end space-x-3">
                <Button variant="secondary" type="button" onClick={() => navigate(PATHS.APP)}>Cancel</Button>
                <Button icon={Zap} onClick={handleBuilderSubmit} loading={triggerLoading} loadingText="Executing...">
                  Execute
                </Button>
              </div>
            </div>
          )}

          {/* Work Pool Tab */}
          {activeTab === 'workpool' && (
            <div className="space-y-6">
              <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
                <div className="md:grid md:grid-cols-3 md:gap-6">
                  <div className="md:col-span-1">
                    <h3 className="text-sm font-semibold leading-6 text-slate-900">Work Pool</h3>
                    <p className="mt-1 text-xs text-slate-500">
                      Scale effortlessly — divide and conquer large datasets by distributing work across parallel shards for faster processing.
                    </p>
                  </div>
                  <div className="mt-5 md:mt-0 md:col-span-2">
                    <WorkPoolForm onSubmit={handleWorkPoolSubmit} loading={triggerLoading} />
                  </div>
                </div>
              </div>

              {triggerError && <ErrorBanner message={triggerError} />}
            </div>
          )}
        </>
      )}
    </div>
  );
};

export default TriggerWorkflowPage;
