import { useState, useEffect, useCallback, useRef } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import { ArrowLeft, Save, Trash2 } from 'lucide-react';
import { Button, ErrorBanner, PageHeader } from '../components/common';
import { useConfigurations } from '../hooks/useConfigurations';
import { WorkflowEditor } from '../components/workflow/WorkflowEditor';
import { TeamPicker } from '../components/workflow/TeamPicker';
import { SkeletonDetail } from '../components/loading/SkeletonDetail';
import { stepInputIds, type WorkflowConfiguration } from '../types/configuration';
import { PATHS } from '../routes/paths';

export const ConfigurationEditorPage = () => {
  const { configId } = useParams<{ configId: string }>();
  const navigate = useNavigate();
  const { currentConfiguration, loading, error, getConfiguration, saveConfiguration, deleteConfiguration } = useConfigurations();

  const isNew = configId === 'new';
  const [jsonError, setJsonError] = useState<string | null>(null);
  const [saveSuccess, setSaveSuccess] = useState(false);
  // Only consulted when the author is on two or more teams; TeamPicker renders
  // nothing otherwise and the backend derives the team itself.
  const [team, setTeam] = useState('');

  // Track latest config from WorkflowEditor via onChange
  const latestConfigRef = useRef<WorkflowConfiguration | null>(null);

  const handleEditorChange = useCallback((config: WorkflowConfiguration | null) => {
    latestConfigRef.current = config;
    setSaveSuccess(false);
    setJsonError(null);
  }, []);

  // Load existing config
  useEffect(() => {
    if (!isNew && configId) {
      getConfiguration(configId).catch(() => {
        // error in Redux state
      });
    }
  }, [configId, isNew, getConfiguration]);

  // Seed the picker from the saved service so re-saving never rewrites its
  // owning team.
  useEffect(() => {
    if (currentConfiguration?.team) setTeam(currentConfiguration.team);
  }, [currentConfiguration?.team]);

  const handleDelete = useCallback(async () => {
    if (!configId || isNew) return;
    if (!confirm('Are you sure you want to delete this configuration?')) return;
    try {
      await deleteConfiguration(configId);
      navigate(PATHS.CONFIGURATIONS);
    } catch {
      // error in Redux state
    }
  }, [configId, isNew, deleteConfiguration, navigate]);

  const handleSave = useCallback(async () => {
    const parsed = latestConfigRef.current;
    if (!parsed) {
      setJsonError('Invalid configuration. Fix errors before saving.');
      return;
    }

    if (!parsed.name) {
      setJsonError('Configuration must have a "name" field');
      return;
    }
    if (!parsed.steps || !Array.isArray(parsed.steps) || parsed.steps.length === 0) {
      setJsonError('Configuration must have at least one step');
      return;
    }
    const stepIds = new Set<number>();
    for (const step of parsed.steps) {
      if (!step.name?.trim()) {
        setJsonError(`Step ${step.id} must have a non-empty name`);
        return;
      }
      if (stepIds.has(step.id)) {
        setJsonError(`Duplicate step ID: ${step.id}`);
        return;
      }
      stepIds.add(step.id);
      const hasProcessor = !!(step.processor_id || step.processor || step.workflow_cfg_id || step.workflow_cfg);
      if (!hasProcessor) {
        setJsonError(`Step "${step.name || step.id}" must have a processor or sub-workflow assigned`);
        return;
      }
      const hasValidIncoming = stepInputIds(step).some((inputId) => inputId === 0 || stepIds.has(inputId));
      if (!hasValidIncoming) {
        setJsonError(`Step "${step.name || step.id}" has no incoming connection`);
        return;
      }
    }
    for (const step of parsed.steps) {
      for (const inputId of stepInputIds(step)) {
        if (inputId !== 0 && !stepIds.has(inputId)) {
          setJsonError(`Step "${step.name || step.id}" references missing input step ${inputId}`);
          return;
        }
      }
    }

    // Auto-generate ID from name if not provided
    const configToSave = { ...parsed };
    if (team) {
      configToSave.team = team;
    }
    if (!configToSave.id) {
      configToSave.id = configToSave.name.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_|_$/g, '');
    }

    try {
      await saveConfiguration(configToSave);
      setSaveSuccess(true);
      setJsonError(null);
      if (isNew) {
        navigate(PATHS.CONFIGURATIONS, { replace: true });
      }
    } catch (err: any) {
      setJsonError(err.message || 'Failed to save configuration');
    }
  }, [saveConfiguration, isNew, navigate, team]);

  if (loading && !isNew && !currentConfiguration) {
    return (
      <div className="space-y-6">
        <button onClick={() => navigate(PATHS.CONFIGURATIONS)} className="flex items-center space-x-2 text-sm text-slate-600 hover:text-slate-900">
          <ArrowLeft size={16} />
          <span>Back to Services</span>
        </button>
        <SkeletonDetail />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Title and primary actions live in the sticky top bar, so Save stays
          reachable however far down the service you have scrolled. */}
      <PageHeader
        back={
          <Button
            variant="ghost"
            icon={ArrowLeft}
            onClick={() => navigate(PATHS.CONFIGURATIONS)}
            className="shrink-0 px-2"
            aria-label="Back to Services"
            title="Back to Services"
          />
        }
        title={isNew ? 'New Service' : 'Edit Service'}
        subtitle={
          isNew
            ? 'Define a new workflow with steps and processors'
            : `Editing: ${currentConfiguration?.name || configId}`
        }
        actions={
          <>
            {!isNew && (
              <Button variant="danger" icon={Trash2} onClick={handleDelete} className="px-3">Delete</Button>
            )}
            <Button icon={Save} onClick={handleSave} loading={loading} loadingText="Saving...">Save</Button>
          </>
        }
      />

      {/* Success message */}
      {saveSuccess && (
        <div className="bg-green-50 border border-green-200 rounded-lg p-3">
          <p className="text-xs text-green-800 font-medium">Service saved successfully!</p>
        </div>
      )}

      {/* Error messages */}
      {(jsonError || error) && <ErrorBanner message={(jsonError || error)!} />}

      {/* Owning team. Renders only when the author belongs to 2+ teams. */}
      <TeamPicker value={team} onChange={setTeam} disabled={loading} />

      {/* Workflow Editor */}
      <WorkflowEditor
        initialConfig={isNew ? undefined : (currentConfiguration || undefined)}
        showTemplates={isNew}
        showMetadataId={true}
        defaultDurable={isNew}
        durableToggleStyle="advanced"
        onChange={handleEditorChange}
        workflowCfgId={isNew ? undefined : (currentConfiguration?.id || configId)}
      />
    </div>
  );
};

export default ConfigurationEditorPage;
