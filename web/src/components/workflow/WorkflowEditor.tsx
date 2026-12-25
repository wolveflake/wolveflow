import { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import Editor from '@monaco-editor/react';
import { Eye, X, Plus, Search, ChevronDown, Trash2, Plug } from 'lucide-react';
import { useProcessors } from '../../hooks/useProcessors';
import { useProcessorSchemas } from '../../hooks/useProcessorSchemas';
import { useConfigurations } from '../../hooks/useConfigurations';
import { useTheme } from '../../contexts/ThemeContext';
import workflowTemplates from '../../workflow-templates.json';
import { DAGViewer } from '../dag/DAGViewer';
import { WorkflowBuilder } from '../dag/WorkflowBuilder';
import { InputMappingBuilder } from '../common/InputMappingBuilder';
import { AttachTriggerMenu } from './AttachTriggerMenu';
import { triggersAPI } from '../../api/triggers';
import { PATHS } from '../../routes/paths';
import type { WorkflowState, StepInfo } from '../../types';
import { stepInputIds, type BranchConfig, type WorkflowConfiguration, type StepConfig } from '../../types/configuration';
import type { FieldSchema } from '../../types/processor';
import type { Trigger } from '../../types/trigger';

const defaultTemplate = workflowTemplates.find((t) => t.id === 'custom') || workflowTemplates[0];
const defaultConfigTemplate = JSON.stringify(defaultTemplate.config, null, 2);

// Platform connectors — wolveflow-managed lambdas that ship with the platform.
// Tokens are pasted by the user into the Processor's secret_configuration_values;
// the lambdas read them from WolveflowRequest.config at invocation time.
const PLATFORM_CONNECTORS: ReadonlyArray<{
  id: string;
  label: string;
  description: string;
  url: string;
}> = [
  { id: 'instagram_poster', label: 'Instagram Post', description: 'Publish image to IG feed', url: 'http://instagram-poster:9080/v1/instagram_poster/lambda' },
  { id: 'dropbox', label: 'Dropbox', description: 'List images with download URLs', url: 'http://dropbox:9080/v1/dropbox/lambda' },
  { id: 'chatgpt', label: 'ChatGPT', description: 'Chat completion via OpenAI', url: 'http://chatgpt:9080/v1/chatgpt/lambda' },
  { id: 'slack', label: 'Slack', description: 'Send message to channel', url: 'http://slack:9080/v1/slack/lambda' },
  { id: 'telegram', label: 'Telegram', description: 'Send message via bot', url: 'http://telegram:9080/v1/telegram/lambda' },
];

const PLATFORM_CONNECTOR_URLS = new Set(PLATFORM_CONNECTORS.map((connector) => connector.url));
const WOLVEFLOW_RESULT_PREFIX = 'result.';

type EditorMode = 'visual' | 'json';

function parseConfig(json: string): WorkflowConfiguration | null {
  try {
    const parsed = JSON.parse(json) as WorkflowConfiguration;
    if (!parsed || typeof parsed !== 'object') return null;
    return {
      ...parsed,
      steps: Array.isArray(parsed.steps) ? parsed.steps : [],
    };
  } catch {
    return null;
  }
}

function configToPreviewState(config: WorkflowConfiguration): WorkflowState {
  const steps: Record<number, StepInfo> = {};
  for (const step of config.steps || []) {
    steps[step.id] = {
      stepId: step.id,
      name: step.name,
      status: 'pending',
      color: '#9CA3AF',
      mtime: 0,
      inputs: stepInputIds(step),
    };
  }
  return {
    workflowId: config.id || 'preview',
    status: 'pending',
    steps,
    ctime: 0,
    mtime: 0,
  };
}

function parseMappingSource(source: string): { stepName: string; fieldPath: string } | null {
  const dot = source.indexOf('.');
  if (dot === -1) return null;
  const stepName = source.substring(0, dot).trim();
  const fieldPath = source.substring(dot + 1).trim();
  if (!stepName || !fieldPath) return null;
  return { stepName, fieldPath };
}

function envelopeOutputSchema(outputSchema?: Record<string, FieldSchema>): Record<string, FieldSchema> | undefined {
  if (!outputSchema) return undefined;

  const envelope: Record<string, FieldSchema> = {};
  for (const [fieldName, schema] of Object.entries(outputSchema)) {
    const mappingFieldName = fieldName.startsWith(WOLVEFLOW_RESULT_PREFIX)
      ? fieldName
      : `${WOLVEFLOW_RESULT_PREFIX}${fieldName}`;
    envelope[mappingFieldName] = schema;
  }
  return envelope;
}

// Resolves a mapping source field path against an enveloped output schema.
// Beyond exact matches, two runtime-valid shapes have no envelope key:
// mapping the whole result object ("step.result"), and paths that descend
// into an object-typed field ("step.result.states.site_a") whose children
// the schema doesn't declare. Returns 'opaque' for the latter — valid, but
// with an unknown type that cannot be checked.
function resolveMappingSourceField(
  outputSchema: Record<string, FieldSchema>,
  fieldPath: string
): FieldSchema | 'opaque' | undefined {
  const exact = outputSchema[fieldPath];
  if (exact) return exact;

  if (fieldPath === 'result') {
    return { type: 'object', required: true, description: 'Entire step result' };
  }

  for (const [key, field] of Object.entries(outputSchema)) {
    if (field.type === 'object' && fieldPath.startsWith(`${key}.`)) {
      return 'opaque';
    }
  }
  return undefined;
}

function processorBranchDefinitions(processor: unknown): BranchConfig[] {
  if (!processor || typeof processor !== 'object') return [];
  const candidate = processor as {
    configurationValues?: Record<string, unknown>;
    configuration_values?: Record<string, unknown>;
  };
  const routes = (candidate.configurationValues || candidate.configuration_values)?.routes;
  if (!Array.isArray(routes)) return [];
  const branches = routes.flatMap((route): BranchConfig[] => {
    if (!route || typeof route !== 'object' || Array.isArray(route)) return [];
    const item = route as Record<string, unknown>;
    return [{
      name: typeof item.name === 'string' ? item.name : '',
      description: typeof item.description === 'string' ? item.description : undefined,
    }];
  });
  if (branches.length > 0 && !branches.some((branch) => branch.name.trim().toLowerCase() === 'continue')) {
    branches.push({ name: 'continue', description: 'Use when no specialized branch applies.' });
  }
  return branches;
}

function getStepWarningMessages(
  step: StepConfig,
  steps: StepConfig[],
  getStepSchema: (step: StepConfig) => { input?: Record<string, FieldSchema>; output?: Record<string, FieldSchema> }
): string[] {
  const warnings: string[] = [];
  const lambdaURL = step.processor?.http?.lambdas?.[0]?.url;
  const hasPlatformConnector = !!lambdaURL && PLATFORM_CONNECTOR_URLS.has(lambdaURL);
  const hasExecutionAssignment = !!(step.processor_id || step.processor || step.workflow_cfg_id || step.workflow_cfg || hasPlatformConnector);

  if (!hasExecutionAssignment) {
    warnings.push('Assign a processor, platform connector, or sub-workflow.');
  }

  if (step.inputs?.length && step.dependencies?.length) {
    warnings.push('Use either legacy inputs or dependencies, not both.');
  }

  const branchCatalog = new Map<string, string>();
  for (const branch of step.branches || []) {
    const name = branch.name.trim().toLowerCase();
    if (!name) warnings.push('Router has an unnamed branch.');
    if (branchCatalog.has(name)) warnings.push(`Branch name "${branch.name}" is duplicated.`);
    branchCatalog.set(name, branch.name);
  }
  if (branchCatalog.size > 0 && !branchCatalog.has('continue')) {
    warnings.push('Conditional routing requires one continue branch.');
  }

  if (branchCatalog.size > 0) {
    const mappedCounts = new Map<string, number>();
    const directConsumers = steps.filter((candidate) => stepInputIds(candidate).includes(step.id));
    for (const consumer of directConsumers) {
      const dependency = (consumer.dependencies || []).find((candidate) => candidate.step_id === step.id);
      if (!dependency?.branches?.length) {
        warnings.push(`Downstream step "${consumer.name}" has an unconditional edge from this router.`);
        continue;
      }
      for (const branchName of dependency.branches) {
        const normalized = branchName.trim().toLowerCase();
        if (!branchCatalog.has(normalized)) {
          warnings.push(`Downstream step "${consumer.name}" references unknown branch "${branchName}".`);
          continue;
        }
        mappedCounts.set(normalized, (mappedCounts.get(normalized) || 0) + 1);
      }
    }
    for (const [normalized, displayName] of branchCatalog) {
      const count = mappedCounts.get(normalized) || 0;
      if (count === 0) warnings.push(`Branch "${displayName}" is not connected.`);
      if (count > 1) warnings.push(`Branch "${displayName}" is connected more than once.`);
    }
  }

  const inputSchema = getStepSchema(step).input;
  const mappings = step.input_mappings || {};
  if (!inputSchema) {
    return warnings;
  }

  const inputIds = new Set(stepInputIds(step));
  const sourceStepByName = new Map(steps.map((sourceStep) => [sourceStep.name, sourceStep]));

  for (const [fieldName, field] of Object.entries(inputSchema)) {
    if (field.required && !mappings[fieldName]?.trim()) {
      warnings.push(`Map required input "${fieldName}".`);
    }
  }

  for (const [destination, source] of Object.entries(mappings)) {
    const destinationField = inputSchema[destination];
    if (!destinationField) {
      warnings.push(`Mapping destination "${destination}" is not in the processor input schema.`);
      continue;
    }

    const parsedSource = parseMappingSource(source);
    if (!parsedSource) {
      warnings.push(`Mapping source "${source}" must use step.field syntax.`);
      continue;
    }

    if (parsedSource.stepName === 'entry') {
      if (!inputIds.has(0)) {
        warnings.push(`Mapping source "${source}" is not an input to this step.`);
      }
      continue;
    }

    const sourceStep = sourceStepByName.get(parsedSource.stepName);
    if (!sourceStep) {
      warnings.push(`Mapping source step "${parsedSource.stepName}" does not exist.`);
      continue;
    }

    if (!inputIds.has(sourceStep.id)) {
      warnings.push(`Mapping source step "${parsedSource.stepName}" is not an input to this step.`);
      continue;
    }

    const outputSchema = getStepSchema(sourceStep).output;
    if (!outputSchema) {
      continue;
    }

    const sourceField = resolveMappingSourceField(outputSchema, parsedSource.fieldPath);
    if (!sourceField) {
      warnings.push(`Mapping source "${source}" is not in the source output schema.`);
      continue;
    }
    if (sourceField === 'opaque') {
      continue;
    }

    if (sourceField.type !== destinationField.type) {
      warnings.push(`Mapping "${source}" to "${destination}" has type mismatch: ${sourceField.type} -> ${destinationField.type}.`);
    }
  }

  return [...new Set(warnings)];
}

export interface WorkflowEditorProps {
  initialConfig?: WorkflowConfiguration;
  showTemplates?: boolean;
  showMetadataId?: boolean;
  defaultDurable?: boolean;
  durableToggleStyle?: 'prominent' | 'advanced';
  onChange?: (config: WorkflowConfiguration | null) => void;
  // workflowCfgId of the workflow being edited. Empty / undefined for new
  // unsaved workflows; the trigger UI is read-only until the workflow has been saved.
  workflowCfgId?: string;
  // When false, the trigger column in the DAG is hidden. Use this for ad-hoc /
  // manual run flows where triggers are not relevant. Defaults to true.
  showTriggers?: boolean;
}

function triggerIsMisconfigured(t: Trigger): boolean {
  switch (t.type) {
    case 'TRIGGER_TYPE_CRON':
      return !t.cronConfig?.cronExpression?.trim();
    case 'TRIGGER_TYPE_SLACK':
      return !t.slackConfig?.signingSecret;
    case 'TRIGGER_TYPE_INSTAGRAM':
      return !t.instagramConfig?.verifyToken?.trim();
    case 'TRIGGER_TYPE_SNAPCHAT':
      return !t.snapchatConfig?.snapAppId?.trim();
    case 'TRIGGER_TYPE_WHATSAPP':
      return !t.whatsappConfig?.verifyToken?.trim();
    default:
      return false;
  }
}

function seedDefaultConfigJson(defaultDurable: boolean): string {
  if (!defaultDurable) return defaultConfigTemplate;
  try {
    const parsed = JSON.parse(defaultConfigTemplate);
    parsed.is_durable = true;
    return JSON.stringify(parsed, null, 2);
  } catch {
    return defaultConfigTemplate;
  }
}

export const WorkflowEditor = ({
  initialConfig,
  showTemplates = true,
  showMetadataId = true,
  defaultDurable = false,
  durableToggleStyle = 'prominent',
  onChange,
  workflowCfgId,
  showTriggers = true,
}: WorkflowEditorProps) => {
  const { resolvedTheme } = useTheme();
  const { processors, fetchProcessors } = useProcessors();
  const {
    configurations: workflowConfigurations,
    loading: workflowConfigurationsLoading,
    error: workflowConfigurationsError,
    fetchConfigurations,
  } = useConfigurations();
  const navigate = useNavigate();

  const [workflowTriggers, setWorkflowTriggers] = useState<Trigger[]>([]);
  const [attachMenuOpen, setAttachMenuOpen] = useState(false);
  const [attachError, setAttachError] = useState<string | null>(null);

  const refreshTriggers = useCallback(async () => {
    if (!workflowCfgId) {
      setWorkflowTriggers([]);
      return;
    }
    try {
      const res = await triggersAPI.list({ workflowCfgId });
      setWorkflowTriggers(res.triggers);
    } catch {
      // Soft fail — keep showing the last successful list.
    }
  }, [workflowCfgId]);

  useEffect(() => {
    refreshTriggers();
  }, [refreshTriggers]);

  const triggerMisconfigured = useMemo(() => {
    const map: Record<string, boolean> = {};
    for (const t of workflowTriggers) {
      if (triggerIsMisconfigured(t)) map[t.triggerId] = true;
    }
    return map;
  }, [workflowTriggers]);

  const handleTriggerClick = useCallback(
    (triggerId: string) => {
      navigate(PATHS.TRIGGER_EDIT(triggerId));
    },
    [navigate]
  );

  const handleAddTriggerClick = useCallback(() => {
    if (!workflowCfgId) {
      navigate(PATHS.TRIGGERS_NEW);
      return;
    }
    setAttachMenuOpen(true);
  }, [navigate, workflowCfgId]);

  const handleAttachTrigger = useCallback(
    async (trigger: Trigger) => {
      if (!workflowCfgId) return;
      setAttachError(null);
      try {
        await triggersAPI.update({ ...trigger, workflowCfgId });
        setAttachMenuOpen(false);
        await refreshTriggers();
      } catch (err: any) {
        setAttachError(err?.message || 'Failed to attach trigger');
      }
    },
    [workflowCfgId, refreshTriggers]
  );

  const handleCreateNewTrigger = useCallback(() => {
    if (!workflowCfgId) {
      navigate(PATHS.TRIGGERS_NEW);
      return;
    }
    navigate(`${PATHS.TRIGGERS_NEW}?workflow_cfg_id=${encodeURIComponent(workflowCfgId)}`);
  }, [navigate, workflowCfgId]);

  const handleDetachTrigger = useCallback(
    async (triggerId: string) => {
      const trigger = workflowTriggers.find((t) => t.triggerId === triggerId);
      if (!trigger) return;
      if (!confirm(`Detach "${trigger.name || 'this trigger'}" from this workflow?\n\nThe trigger stays in your library and can be attached elsewhere.`)) {
        return;
      }
      setAttachError(null);
      try {
        // Clear workflow_cfg_id and force DISABLED — the backend rejects an
        // enabled trigger with no workflow assignment.
        await triggersAPI.update({ ...trigger, workflowCfgId: '', status: 'TRIGGER_STATUS_DISABLED' });
        await refreshTriggers();
      } catch (err: any) {
        setAttachError(err?.message || 'Failed to detach trigger');
      }
    },
    [workflowTriggers, refreshTriggers]
  );


  const [configJson, setConfigJson] = useState(
    initialConfig ? JSON.stringify(initialConfig, null, 2) : seedDefaultConfigJson(defaultDurable)
  );
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [editorMode, setEditorMode] = useState<EditorMode>('visual');
  const [showPreview, setShowPreview] = useState(true);
  const [selectedStepId, setSelectedStepId] = useState<number | null>(null);

  // Template picker state
  const [templateId, setTemplateId] = useState('custom');
  const [templateSearch, setTemplateSearch] = useState('');
  const [templateDropdownOpen, setTemplateDropdownOpen] = useState(false);
  const templateComboboxRef = useRef<HTMLDivElement>(null);

  // Sync when initialConfig changes (e.g. loading existing config)
  useEffect(() => {
    if (initialConfig) {
      setConfigJson(JSON.stringify(initialConfig, null, 2));
    }
  }, [initialConfig]);

  useEffect(() => {
    fetchProcessors();
    fetchConfigurations();
  }, [fetchConfigurations, fetchProcessors]);

  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (templateComboboxRef.current && !templateComboboxRef.current.contains(e.target as Node)) {
        setTemplateDropdownOpen(false);
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  const filteredTemplates = useMemo(() => {
    if (!templateSearch.trim()) return workflowTemplates;
    const q = templateSearch.toLowerCase();
    return workflowTemplates.filter(
      (t) => t.name.toLowerCase().includes(q) || t.description.toLowerCase().includes(q)
    );
  }, [templateSearch]);

  const selectedTemplate = useMemo(
    () => workflowTemplates.find((t) => t.id === templateId) || defaultTemplate,
    [templateId]
  );

  const handleTemplateSelect = useCallback((id: string) => {
    const tmpl = workflowTemplates.find((t) => t.id === id);
    if (!tmpl) return;
    const currentTemplateJson = JSON.stringify(
      (workflowTemplates.find((t) => t.id === templateId) || defaultTemplate).config,
      null,
      2
    );
    if (configJson !== currentTemplateJson) {
      if (!confirm('Switching templates will discard your current changes. Continue?')) return;
    }
    setTemplateId(id);
    const newJson = JSON.stringify(tmpl.config, null, 2);
    setConfigJson(newJson);
    setTemplateSearch('');
    setTemplateDropdownOpen(false);
    setSelectedStepId(null);
  }, [templateId, configJson]);

  const parsedConfig = useMemo(() => parseConfig(configJson), [configJson]);

  // Notify parent of changes
  useEffect(() => {
    onChange?.(parsedConfig);
  }, [parsedConfig, onChange]);

  const processorIds = useMemo(() => {
    if (!parsedConfig?.steps) return [];
    return [...new Set(parsedConfig.steps
      .map((s) => s.processor_id)
      .filter((id): id is string => !!id))];
  }, [parsedConfig]);

  const { processors: processorCache } = useProcessorSchemas(processorIds);
  const processorById = useMemo(
    () => Object.fromEntries(processors.map((processor) => [processor.id, processor])),
    [processors]
  );

  const visualSteps = useMemo(
    () => (parsedConfig?.steps || []).map((step) => {
      const processor = step.processor_id
        ? processorCache[step.processor_id] || processorById[step.processor_id]
        : step.processor;
      const branches = processorBranchDefinitions(processor);
      return branches.length > 0 ? { ...step, branches } : step;
    }),
    [parsedConfig?.steps, processorCache, processorById]
  );

  const getStepSchema = useCallback(
    (step: StepConfig): { input?: Record<string, FieldSchema>; output?: Record<string, FieldSchema> } => {
      if (step.processor_id) {
        const proc = processorCache[step.processor_id] || processorById[step.processor_id];
        if (proc) {
          return { input: proc.inputSchema, output: envelopeOutputSchema(proc.outputSchema) };
        }
      }
      if (step.processor) {
        return {
          input: step.processor.input_schema,
          output: envelopeOutputSchema(step.processor.output_schema),
        };
      }
      return {};
    },
    [processorCache, processorById]
  );

  const selectedStep = useMemo(() => {
    if (selectedStepId === null || !parsedConfig?.steps) return null;
    return parsedConfig.steps.find((s) => s.id === selectedStepId) ?? null;
  }, [selectedStepId, parsedConfig]);

  const subWorkflowOptions = useMemo(() => {
    const currentWorkflowID = workflowCfgId || parsedConfig?.id;
    return workflowConfigurations.filter((workflow) => workflow.id && workflow.id !== currentWorkflowID);
  }, [parsedConfig?.id, workflowCfgId, workflowConfigurations]);

  const stepNameById = useMemo(() => {
    const entries: [number, string][] = (parsedConfig?.steps || []).map((step) => [step.id, step.name]);
    return new Map<number, string>(entries);
  }, [parsedConfig]);

  const sourceSteps = useMemo(() => {
    if (!selectedStep || !parsedConfig?.steps) return [];
    const inputIds = new Set(stepInputIds(selectedStep).filter((id) => id !== 0));
    return parsedConfig.steps
      .filter((s) => inputIds.has(s.id))
      .map((s) => ({
        name: s.name,
        outputSchema: getStepSchema(s).output,
      }));
  }, [selectedStep, parsedConfig, getStepSchema]);

  const stepWarnings = useMemo(() => {
    if (!parsedConfig?.steps) return {};
    const warnings: Record<number, string[]> = {};
    for (const step of visualSteps) {
      const messages = getStepWarningMessages(step, visualSteps, getStepSchema);
      if (messages.length > 0) {
        warnings[step.id] = messages;
      }
    }
    return warnings;
  }, [parsedConfig, visualSteps, getStepSchema]);

  const selectedStepWarnings = selectedStep ? stepWarnings[selectedStep.id] || [] : [];

  const handleStepClick = useCallback((stepId: number) => {
    setSelectedStepId((prev) => (prev === stepId ? null : stepId));
  }, []);

  const updateParsedConfig = useCallback(
    (updater: (config: WorkflowConfiguration) => WorkflowConfiguration) => {
      if (!parsedConfig) return;
      const updated = updater(parsedConfig);
      setConfigJson(JSON.stringify(updated, null, 2));
    },
    [parsedConfig]
  );

  const handleAddStep = useCallback((sourceStepId: number | null = null, branchName?: string) => {
    if (!parsedConfig) return;
    const maxStepId = parsedConfig.steps.reduce((maxId, step) => Math.max(maxId, step.id || 0), 0);
    const newStepId = maxStepId + 1;
    const fallbackProcessorId = processors[0]?.id;
    const newStep: StepConfig = {
      id: newStepId,
      name: `step_${newStepId}`,
      ...(branchName && sourceStepId !== null
        ? { dependencies: [{ step_id: sourceStepId, branches: [branchName] }] }
        : { inputs: [sourceStepId === null ? 0 : sourceStepId] }),
      ...(fallbackProcessorId ? { processor_id: fallbackProcessorId } : {}),
    };
    updateParsedConfig((config) => ({
      ...config,
      steps: [...(config.steps || []), newStep],
    }));
    setSelectedStepId(newStepId);
  }, [parsedConfig, processors, updateParsedConfig]);

  const handleDeleteSelectedStep = useCallback(() => {
    if (selectedStepId === null) return;
    updateParsedConfig((config) => ({
      ...config,
      steps: (config.steps || [])
        .filter((step) => step.id !== selectedStepId)
        .map((step) => ({
          ...step,
          inputs: (step.inputs || []).filter((inputId) => inputId !== selectedStepId),
          dependencies: step.dependencies?.filter((dependency) => dependency.step_id !== selectedStepId),
        })),
      result_step_ids: config.result_step_ids?.filter((stepId) => stepId !== selectedStepId),
    }));
    setSelectedStepId(null);
  }, [selectedStepId, updateParsedConfig]);

  const handleStepDependencyAdd = useCallback(
    (sourceStepId: number | null, targetStepId: number, branchName?: string) => {
      updateParsedConfig((config) => {
        const sourceID = sourceStepId === null ? 0 : sourceStepId;
        const normalizedBranch = branchName?.trim().toLowerCase();
        return {
          ...config,
          steps: (config.steps || []).map((step) => {
            let dependencies = step.dependencies;

            if (normalizedBranch && sourceStepId !== null) {
              const hasExistingBinding = step.dependencies?.some(
                (dependency) =>
                  dependency.step_id === sourceID &&
                  (dependency.branches || []).some(
                    (candidate) => candidate.trim().toLowerCase() === normalizedBranch
                  )
              );
              if (step.id !== targetStepId && !hasExistingBinding) return step;

              dependencies = dependencies || (step.inputs || []).map((inputID) => ({ step_id: inputID }));
              dependencies = dependencies
                .map((dependency) =>
                  dependency.step_id === sourceID
                    ? {
                        ...dependency,
                        branches: (dependency.branches || []).filter(
                          (candidate) => candidate.trim().toLowerCase() !== normalizedBranch
                        ),
                      }
                    : dependency
                )
                .filter((dependency) => dependency.step_id !== sourceID || (dependency.branches || []).length > 0);

              if (step.id !== targetStepId) {
                return { ...step, inputs: undefined, dependencies };
              }

              const existing = dependencies.find((dependency) => dependency.step_id === sourceID);
              const nextDependencies = existing
                ? dependencies.map((dependency) =>
                    dependency.step_id === sourceID
                      ? { ...dependency, branches: [...(dependency.branches || []), branchName!.trim()] }
                      : dependency
                  )
                : [...dependencies, { step_id: sourceID, branches: [branchName!.trim()] }];
              return { ...step, inputs: undefined, dependencies: nextDependencies };
            }

            if (step.id !== targetStepId) return step;
            if (step.dependencies?.length) {
              if (step.dependencies.some((dependency) => dependency.step_id === sourceID)) return step;
              return { ...step, dependencies: [...step.dependencies, { step_id: sourceID }] };
            }
            const nextInputs = new Set(step.inputs || []);
            nextInputs.add(sourceID);
            return { ...step, inputs: Array.from(nextInputs).sort((a, b) => a - b) };
          }),
        };
      });
    },
    [updateParsedConfig]
  );

  const handleStepDependencyRemove = useCallback(
    (sourceStepId: number | null, targetStepId: number, branchName?: string) => {
      updateParsedConfig((config) => ({
        ...config,
        steps: (config.steps || []).map((step) => {
          if (step.id === targetStepId) {
            const inputToRemove = sourceStepId === null ? 0 : sourceStepId;
            if (step.dependencies?.length) {
              if (branchName) {
                const normalizedBranch = branchName.trim().toLowerCase();
                const dependencies = step.dependencies
                  .map((dependency) =>
                    dependency.step_id === inputToRemove
                      ? {
                          ...dependency,
                          branches: dependency.branches?.filter(
                            (candidate) => candidate.trim().toLowerCase() !== normalizedBranch
                          ),
                        }
                      : dependency
                  )
                  .filter(
                    (dependency) =>
                      dependency.step_id !== inputToRemove || (dependency.branches || []).length > 0
                  );
                return { ...step, dependencies };
              }
              return { ...step, dependencies: step.dependencies.filter((dependency) => dependency.step_id !== inputToRemove) };
            }
            return { ...step, inputs: (step.inputs || []).filter((id) => id !== inputToRemove) };
          }
          return step;
        }),
      }));
    },
    [updateParsedConfig]
  );

  const handleMappingChange = useCallback(
    (mappings: Record<string, string>) => {
      if (selectedStepId === null) return;
      updateParsedConfig((config) => ({
        ...config,
        steps: (config.steps || []).map((s) =>
          s.id === selectedStepId
            ? { ...s, input_mappings: Object.keys(mappings).length > 0 ? mappings : undefined }
            : s
        ),
      }));
    },
    [selectedStepId, updateParsedConfig]
  );

  const handleEditorChange = useCallback((value: string | undefined) => {
    setConfigJson(value || '{}');
  }, []);

  useEffect(() => {
    if (selectedStepId === null) return;
    const stepExists = !!parsedConfig?.steps?.some((step) => step.id === selectedStepId);
    if (!stepExists) setSelectedStepId(null);
  }, [selectedStepId, parsedConfig]);

  const previewState = useMemo(() => {
    if (!parsedConfig || !parsedConfig.steps || parsedConfig.steps.length === 0) return null;
    return configToPreviewState(parsedConfig);
  }, [parsedConfig]);

  return (
    <div className="space-y-6">
      {showTriggers && attachMenuOpen && workflowCfgId && (
        <AttachTriggerMenu
          workflowCfgId={workflowCfgId}
          alreadyAttachedIds={new Set(workflowTriggers.map((t) => t.triggerId))}
          onAttach={handleAttachTrigger}
          onCreateNew={handleCreateNewTrigger}
          onClose={() => setAttachMenuOpen(false)}
        />
      )}

      {attachError && (
        <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
          {attachError}
        </div>
      )}

      {/* Mode toggle + preview button */}
      <div className="flex items-center space-x-2">
        <div className="inline-flex rounded-lg border border-slate-300 overflow-hidden">
          <button
            type="button"
            onClick={() => setEditorMode('visual')}
            className={`px-3 py-2 text-xs font-medium transition-colors ${
              editorMode === 'visual' ? 'bg-[var(--wf-primary-bg)] text-white' : 'bg-white text-slate-700 hover:bg-slate-50'
            }`}
          >
            Visual
          </button>
          <button
            type="button"
            onClick={() => setEditorMode('json')}
            className={`px-3 py-2 text-xs font-medium transition-colors ${
              editorMode === 'json' ? 'bg-[var(--wf-primary-bg)] text-white' : 'bg-white text-slate-700 hover:bg-slate-50'
            }`}
          >
            JSON
          </button>
        </div>
        <button
          onClick={() => setShowPreview(!showPreview)}
          disabled={editorMode !== 'json'}
          className={`flex items-center space-x-2 px-3 py-2 text-xs rounded-lg border font-medium transition-all duration-200 ${
            editorMode === 'json' && showPreview
              ? 'border-[var(--wf-accent)] text-[var(--wf-primary-soft-text)] bg-[var(--wf-primary-soft-bg)]'
              : 'border-slate-300 text-slate-700 hover:bg-slate-50'
          }`}
        >
          <Eye size={14} />
          <span>Preview</span>
        </button>
      </div>

      {/* Template picker */}
      {showTemplates && (
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-5 relative z-20">
          <h2 className="text-xs font-semibold text-slate-700 mb-3">Service Template</h2>
          <p className="text-[10px] text-slate-400 mb-3">Choose a starting template or select Custom to build from scratch</p>
          <div ref={templateComboboxRef} className="relative w-72">
            {!templateDropdownOpen ? (
              <div
                className="flex items-center justify-between w-full px-3 py-2 text-xs border border-slate-300 rounded-lg cursor-pointer hover:border-slate-400"
                onClick={() => setTemplateDropdownOpen(true)}
              >
                <div className="truncate">
                  <span className="text-slate-900 font-medium">{selectedTemplate.name}</span>
                  <span className="text-slate-400 ml-2">{selectedTemplate.description}</span>
                </div>
                <ChevronDown size={12} className="text-slate-400 flex-shrink-0 ml-2" />
              </div>
            ) : (
              <div className="relative">
                <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                <input
                  type="text"
                  value={templateSearch}
                  onChange={(e) => setTemplateSearch(e.target.value)}
                  onFocus={() => setTemplateDropdownOpen(true)}
                  placeholder="Search templates..."
                  className="w-full px-3 py-2 pl-8 pr-8 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                  autoComplete="off"
                  autoFocus
                />
                <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
              </div>
            )}
            {templateDropdownOpen && (
              <div className="absolute z-30 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                {filteredTemplates.length > 0 ? (
                  filteredTemplates.map((tmpl) => (
                    <button
                      key={tmpl.id}
                      type="button"
                      onClick={() => handleTemplateSelect(tmpl.id)}
                      className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${tmpl.id === templateId ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
                    >
                      <div className="text-xs font-medium text-slate-900">{tmpl.name}</div>
                      <div className="text-[10px] text-slate-400 truncate">{tmpl.description}</div>
                    </button>
                  ))
                ) : (
                  <div className="px-3 py-4 text-center">
                    <p className="text-[10px] text-slate-400">No templates found</p>
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}

      {editorMode === 'visual' ? (
        parsedConfig ? (
          <>
            {/* Metadata */}
            <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-5">
              <h2 className="text-xs font-semibold text-slate-700 mb-4">Service Metadata</h2>
              <div className={`grid gap-4 ${showMetadataId ? 'grid-cols-1 md:grid-cols-3' : 'grid-cols-1 md:grid-cols-2'}`}>
                {showMetadataId && (
                  <div>
                    <label className="block text-xs font-medium text-slate-700 mb-1">ID (optional)</label>
                    <input
                      type="text"
                      value={parsedConfig.id || ''}
                      onChange={(e) => updateParsedConfig((cfg) => ({ ...cfg, id: e.target.value || undefined }))}
                      placeholder="auto-generated on save"
                      className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                    />
                  </div>
                )}
                <div>
                  <label className="block text-xs font-medium text-slate-700 mb-1">Name</label>
                  <input
                    type="text"
                    value={parsedConfig.name || ''}
                    onChange={(e) => updateParsedConfig((cfg) => ({ ...cfg, name: e.target.value }))}
                    className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-slate-700 mb-1">Description</label>
                  <input
                    type="text"
                    value={parsedConfig.description || ''}
                    onChange={(e) => updateParsedConfig((cfg) => ({ ...cfg, description: e.target.value || undefined }))}
                    className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                  />
                </div>
              </div>
              {/* Durable toggle */}
              {(() => {
                const effectiveDurable = parsedConfig.is_durable ?? defaultDurable;
                const toggleNode = (
                  <div className="flex items-center space-x-3">
                    <button
                      type="button"
                      role="switch"
                      aria-checked={effectiveDurable}
                      onClick={() => updateParsedConfig((cfg) => ({ ...cfg, is_durable: !(cfg.is_durable ?? defaultDurable) }))}
                      className={`relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-[var(--wf-accent)] focus:ring-offset-2 ${
                        effectiveDurable ? 'bg-[var(--wf-accent)]' : 'bg-slate-200'
                      }`}
                    >
                      <span
                        className={`pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out ${
                          effectiveDurable ? 'translate-x-4' : 'translate-x-0'
                        }`}
                      />
                    </button>
                    <div>
                      <label className="text-xs font-medium text-slate-700">Durable</label>
                      <p className="text-[10px] text-slate-500">
                        {effectiveDurable
                          ? 'Workflow state persisted to durable storage (survives restarts)'
                          : 'Workflow runs in-memory (fast, lost on restart)'}
                      </p>
                    </div>
                  </div>
                );
                if (durableToggleStyle === 'advanced') {
                  return (
                    <div className="mt-4">
                      <button
                        type="button"
                        onClick={() => setShowAdvanced((v) => !v)}
                        className="text-[11px] font-medium text-slate-500 hover:text-slate-700 inline-flex items-center space-x-1"
                      >
                        <ChevronDown
                          size={12}
                          className={`transition-transform ${showAdvanced ? '' : '-rotate-90'}`}
                        />
                        <span>Advanced</span>
                      </button>
                      {showAdvanced && <div className="mt-3 pl-4 border-l-2 border-slate-200">{toggleNode}</div>}
                    </div>
                  );
                }
                return <div className="mt-4">{toggleNode}</div>;
              })()}
            </div>

            {/* Visual builder + Step inspector */}
            <div
              className={`grid gap-4 ${
                selectedStep ? 'grid-cols-1 lg:grid-cols-3' : 'grid-cols-1'
              }`}
            >
              <div
                className={`bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden ${
                  selectedStep ? 'lg:col-span-2' : ''
                }`}
              >
                <div className="px-4 py-3 border-b border-slate-200 bg-slate-50 flex items-center justify-between">
                  <div>
                    <h2 className="text-xs font-semibold text-slate-700">Visual Service Builder</h2>
                    <p className="text-[10px] text-slate-500 mt-1">Connect nodes to define dependencies. Click a step to edit it, or an edge to remove a connection.</p>
                  </div>
                  <button
                    type="button"
                    onClick={() => handleAddStep(null)}
                    className="flex items-center space-x-1 px-3 py-1.5 text-xs font-medium rounded-lg border border-[var(--wf-accent)] text-[var(--wf-primary-soft-text)] hover:bg-[var(--wf-primary-soft-bg)]"
                  >
                    <Plus size={12} />
                    <span>Add Step</span>
                  </button>
                </div>
                <div className="p-4">
                  <WorkflowBuilder
                    steps={visualSteps}
                    stepWarnings={stepWarnings}
                    selectedStepId={selectedStepId}
                    onStepClick={handleStepClick}
                    onConnectSteps={handleStepDependencyAdd}
                    onDisconnectSteps={handleStepDependencyRemove}
                    onAddStepFrom={handleAddStep}
                    triggers={showTriggers ? workflowTriggers : undefined}
                    triggerMisconfigured={showTriggers ? triggerMisconfigured : undefined}
                    onTriggerClick={showTriggers ? handleTriggerClick : undefined}
                    onAddTriggerClick={showTriggers ? handleAddTriggerClick : undefined}
                    onDetachTrigger={showTriggers ? handleDetachTrigger : undefined}
                  />
                </div>
              </div>

              {selectedStep && (
                <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
                  <div className="px-4 py-3 border-b border-slate-200 bg-slate-50 flex items-center justify-between">
                    <h2 className="text-xs font-semibold text-slate-700">Step Inspector</h2>
                    <button
                      type="button"
                      onClick={() => setSelectedStepId(null)}
                      className="p-1 text-slate-400 hover:text-slate-600 rounded transition-colors"
                      aria-label="Close inspector"
                    >
                      <X size={14} />
                    </button>
                  </div>
                  <div className="px-3 py-4 space-y-4">
                    <div>
                      <label className="block text-xs font-medium text-slate-700 mb-1">Step ID</label>
                      <input
                        type="text"
                        value={String(selectedStep.id)}
                        readOnly
                        className="w-full px-3 py-2 text-xs border border-slate-300 bg-slate-50 rounded-lg text-slate-500"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-slate-700 mb-1">Step Name</label>
                      <input
                        type="text"
                        value={selectedStep.name || ''}
                        onChange={(e) =>
                          updateParsedConfig((cfg) => ({
                            ...cfg,
                            steps: cfg.steps.map((step) =>
                              step.id === selectedStep.id ? { ...step, name: e.target.value } : step
                            ),
                          }))
                        }
                        className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                      />
                    </div>
                    {selectedStepWarnings.length > 0 && (
                      <div className="rounded border border-amber-200 bg-amber-50 px-3 py-2">
                        <p className="text-[10px] font-semibold text-amber-800">Step needs configuration</p>
                        <ul className="mt-1 space-y-0.5 text-[10px] text-amber-700">
                          {selectedStepWarnings.map((warning) => (
                            <li key={warning}>{warning}</li>
                          ))}
                        </ul>
                      </div>
                    )}
                    <div className="space-y-3">
                      <div>
                        <label className="block text-xs font-medium text-slate-700 mb-1">Execution type</label>
                        <select
                          value={selectedStep.workflow_cfg_id !== undefined || selectedStep.workflow_cfg !== undefined ? 'sub_workflow' : 'processor'}
                          onChange={(event) =>
                            updateParsedConfig((cfg) => ({
                              ...cfg,
                              steps: cfg.steps.map((step) => {
                                if (step.id !== selectedStep.id) return step;
                                return event.target.value === 'sub_workflow'
                                  ? {
                                      ...step,
                                      processor_id: undefined,
                                      processor: undefined,
                                      input_mappings: undefined,
                                      workflow_cfg_id: step.workflow_cfg ? undefined : step.workflow_cfg_id ?? '',
                                    }
                                  : {
                                      ...step,
                                      workflow_cfg_id: undefined,
                                      workflow_cfg: undefined,
                                    };
                              }),
                            }))
                          }
                          className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                        >
                          <option value="processor">Processor</option>
                          <option value="sub_workflow">Sub-service</option>
                        </select>
                      </div>

                      {selectedStep.workflow_cfg_id !== undefined || selectedStep.workflow_cfg !== undefined ? (
                        <div>
                          <label className="block text-xs font-medium text-slate-700 mb-1">Target service</label>
                          <select
                            value={selectedStep.workflow_cfg ? '__inline__' : selectedStep.workflow_cfg_id || ''}
                            onChange={(event) =>
                              updateParsedConfig((cfg) => ({
                                ...cfg,
                                steps: cfg.steps.map((step) =>
                                  step.id === selectedStep.id
                                    ? {
                                        ...step,
                                        workflow_cfg_id: event.target.value,
                                        workflow_cfg: undefined,
                                        processor_id: undefined,
                                        processor: undefined,
                                        input_mappings: undefined,
                                      }
                                    : step
                                ),
                              }))
                            }
                            className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                          >
                            <option value="">Select service...</option>
                            {selectedStep.workflow_cfg && <option value="__inline__">Inline service (JSON mode)</option>}
                            {selectedStep.workflow_cfg_id && !subWorkflowOptions.some((workflow) => workflow.id === selectedStep.workflow_cfg_id) && (
                              <option value={selectedStep.workflow_cfg_id} disabled>
                                Missing or current workflow: {selectedStep.workflow_cfg_id}
                              </option>
                            )}
                            {subWorkflowOptions.map((workflow) => (
                              <option key={workflow.id} value={workflow.id}>
                                {workflow.name} ({workflow.id})
                              </option>
                            ))}
                          </select>
                          <p className="mt-1 text-[10px] text-slate-500">
                            This step starts the selected service and waits for it to complete.
                          </p>
                          {workflowConfigurationsLoading && <p className="mt-1 text-[10px] text-slate-400">Loading services...</p>}
                          {workflowConfigurationsError && (
                            <button
                              type="button"
                              onClick={() => fetchConfigurations()}
                              className="mt-1 text-[10px] font-medium text-red-600 hover:text-red-800"
                            >
                              Failed to load services. Retry
                            </button>
                          )}
                          {!workflowConfigurationsLoading && !workflowConfigurationsError && subWorkflowOptions.length === 0 && (
                            <button
                              type="button"
                              onClick={() => navigate(PATHS.CONFIGURATIONS_NEW)}
                              className="mt-1 text-[10px] font-medium text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)]"
                            >
                              Create a service first
                            </button>
                          )}
                        </div>
                      ) : (
                        <>
                          <div>
                            <label className="block text-xs font-medium text-slate-700 mb-1">Processor</label>
                            <select
                              value={selectedStep.processor_id || ''}
                              onChange={(event) =>
                                updateParsedConfig((cfg) => ({
                                  ...cfg,
                                  steps: cfg.steps.map((step) =>
                                    step.id === selectedStep.id
                                      ? {
                                          ...step,
                                          processor_id: event.target.value || undefined,
                                          processor: undefined,
                                          workflow_cfg_id: undefined,
                                          workflow_cfg: undefined,
                                        }
                                      : step
                                  ),
                                }))
                              }
                              className="w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                            >
                              <option value="">Select processor...</option>
                              {processors.map((processor) => (
                                <option key={processor.id} value={processor.id}>
                                  {processor.id}
                                </option>
                              ))}
                            </select>
                            {processors.length === 0 && !selectedStep.processor && (
                              <p className="text-[10px] text-slate-500 mt-1">No registered processors. Use a lambda preset below or switch to JSON mode.</p>
                            )}
                            {!selectedStep.processor_id && !selectedStep.processor && (
                              <div className="mt-2 px-2 py-1.5 bg-amber-50 border border-amber-200 rounded">
                                <p className="text-[10px] text-amber-700 font-medium">No processor assigned — use a preset below or select one above</p>
                              </div>
                            )}
                          </div>

                          <div>
                            <label className="flex items-center gap-1 text-[10px] font-medium text-slate-500 mb-1.5">
                              <Plug size={10} />
                              Platform Connectors
                            </label>
                            <div className="grid grid-cols-2 gap-1.5">
                              {PLATFORM_CONNECTORS.map((preset) => {
                                const isActive = selectedStep.processor?.http?.lambdas?.[0]?.url === preset.url;
                                return (
                                  <button
                                    key={preset.id}
                                    type="button"
                                    onClick={() =>
                                      updateParsedConfig((cfg) => ({
                                        ...cfg,
                                        steps: cfg.steps.map((step) =>
                                          step.id === selectedStep.id
                                            ? {
                                                ...step,
                                                processor_id: undefined,
                                                processor: { http: { lambdas: [{ url: preset.url }] } },
                                                workflow_cfg_id: undefined,
                                                workflow_cfg: undefined,
                                              }
                                            : step
                                        ),
                                      }))
                                    }
                                    className={`text-left px-2 py-1.5 rounded border text-[10px] transition-colors ${
                                      isActive
                                        ? 'border-[var(--wf-accent)] bg-[var(--wf-primary-soft-bg)] ring-1 ring-[var(--wf-accent)]'
                                        : 'border-slate-200 hover:border-slate-300 hover:bg-slate-50'
                                    }`}
                                  >
                                    <div className="font-medium text-slate-800 truncate">{preset.label}</div>
                                    <div className="text-slate-400 truncate">{preset.description}</div>
                                  </button>
                                );
                              })}
                            </div>
                            {selectedStep.processor?.http?.lambdas?.[0]?.url && (
                              <p className="mt-1.5 text-[10px] text-slate-400 font-mono truncate">
                                {selectedStep.processor.http.lambdas[0].url}
                              </p>
                            )}
                          </div>
                        </>
                      )}
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-slate-700 mb-1">Inputs</label>
                      <div className="flex flex-wrap gap-1.5">
                        {stepInputIds(selectedStep).length === 0 ? (
                          <span className="text-[10px] text-slate-500">No dependencies</span>
                        ) : (
                          stepInputIds(selectedStep).map((inputId) => (
                            <span
                              key={inputId}
                              className="px-2 py-0.5 rounded-full text-[10px] font-medium bg-slate-100 text-slate-700 border border-slate-200"
                            >
                              {inputId === 0 ? 'entry' : `${inputId} (${stepNameById.get(inputId) || 'unknown'})`}
                            </span>
                          ))
                        )}
                      </div>
                    </div>
                    {selectedStep.workflow_cfg_id === undefined && selectedStep.workflow_cfg === undefined && (
                      <InputMappingBuilder
                        mappings={selectedStep.input_mappings || {}}
                        onChange={handleMappingChange}
                        inputSchema={getStepSchema(selectedStep).input}
                        sourceSteps={sourceSteps}
                      />
                    )}
                    <button
                      type="button"
                      onClick={handleDeleteSelectedStep}
                      className="w-full flex items-center justify-center space-x-2 px-3 py-2 text-xs rounded-lg border border-red-300 text-red-700 hover:bg-red-50 font-medium transition-colors"
                    >
                      <Trash2 size={12} />
                      <span>Delete Step</span>
                    </button>
                  </div>
                </div>
              )}
            </div>
          </>
        ) : (
          <div className="bg-amber-50 border border-amber-200 rounded-lg p-4">
            <p className="text-xs text-amber-800 font-medium">
              Visual builder is unavailable because JSON is invalid. Switch to JSON mode and fix syntax first.
            </p>
          </div>
        )
      ) : (
        <>
          <div className={`grid gap-6 ${showPreview ? 'grid-cols-1 lg:grid-cols-2' : 'grid-cols-1'}`}>
            <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
              <div className="px-4 py-3 border-b border-slate-200 bg-slate-50">
                <h2 className="text-xs font-semibold text-slate-700">Service Configuration JSON</h2>
              </div>
              <div className="border-t border-slate-200">
                <Editor
                  height="600px"
                  defaultLanguage="json"
                  value={configJson}
                  onChange={handleEditorChange}
                  options={{
                    minimap: { enabled: false },
                    fontSize: 12,
                    lineNumbers: 'on',
                    scrollBeyondLastLine: false,
                    automaticLayout: true,
                    tabSize: 2,
                    wordWrap: 'on',
                  }}
                  theme={resolvedTheme === 'dark' ? 'vs-dark' : 'vs-light'}
                />
              </div>
            </div>

            {showPreview && (
              <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
                <div className="px-4 py-3 border-b border-slate-200 bg-slate-50">
                  <h2 className="text-xs font-semibold text-slate-700">DAG Preview</h2>
                </div>
                <div className="p-0">
                  {previewState && previewState.steps && Object.keys(previewState.steps).length > 0 ? (
                    <DAGViewer workflow={previewState} onStepClick={handleStepClick} />
                  ) : (
                    <div className="flex items-center justify-center h-[600px] text-slate-400">
                      <p className="text-sm">Enter valid JSON with steps to see DAG preview</p>
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>

          {selectedStep && (
            <div className="bg-white rounded-xl shadow-sm border border-slate-200 overflow-hidden">
              <div className="px-4 py-3 border-b border-slate-200 bg-slate-50 flex items-center justify-between">
                <h2 className="text-xs font-semibold text-slate-700">
                  Step: <span className="font-mono">{selectedStep.name}</span> — Input Mappings
                </h2>
                <button
                  onClick={() => setSelectedStepId(null)}
                  className="p-1 text-slate-400 hover:text-slate-600 rounded transition-colors"
                >
                  <X size={14} />
                </button>
              </div>
              <div className="p-4">
                <InputMappingBuilder
                  mappings={selectedStep.input_mappings || {}}
                  onChange={handleMappingChange}
                  inputSchema={getStepSchema(selectedStep).input}
                  sourceSteps={sourceSteps}
                />
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
};
