import { useState, useCallback, useEffect, useRef, useMemo, type Dispatch, type SetStateAction } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import Editor from '@monaco-editor/react';
import { ArrowLeft, Save, ChevronDown, Search, X, ExternalLink, ChevronRight } from 'lucide-react';
import { Button, ErrorBanner } from '../components/common';
import { useTheme } from '../contexts/ThemeContext';
import { useTriggers } from '../hooks/useTriggers';
import { useConfigurations } from '../hooks/useConfigurations';
import { useSecrets } from '../hooks/useSecrets';
import type { Trigger, CronTriggerConfig, WebhookTriggerConfig, SlackTriggerConfig, TelegramTriggerConfig, InstagramTriggerConfig, SnapchatTriggerConfig, WhatsAppTriggerConfig } from '../types/trigger';
import { PATHS } from '../routes/paths';
import {
  TRIGGER_TYPE_OPTIONS,
  TRIGGER_TYPE_HELP,
  EMPTY_SECRET_EDITOR,
  secretValueToEditorState,
  buildSecretValue,
  validateSecretEditor,
  type TriggerType,
  type SecretSource,
  type SecretEditorState,
  type FieldErrors,
} from '../components/triggers/triggerFormUtils';

type SecretEditorMode = 'secretRef' | 'advanced';
type SecretFieldId = 'webhookSecret' | 'slackSigningSecret';


export const CreateTriggerPage = () => {
  const { resolvedTheme } = useTheme();
  const navigate = useNavigate();
  const { triggerId } = useParams<{ triggerId: string }>();
  const [searchParams] = useSearchParams();
  const prefilledWorkflowCfgId = searchParams.get('workflow_cfg_id') || '';
  const isEdit = !!triggerId && triggerId !== 'new';
  const { createTrigger, updateTrigger, getTrigger, loading, error } = useTriggers();
  const { configurations, fetchConfigurations } = useConfigurations();
  const { secrets, fetchSecrets } = useSecrets();
  const [loaded, setLoaded] = useState(false);

  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [triggerType, setTriggerType] = useState<TriggerType>('TRIGGER_TYPE_CRON');
  const [workflowCfgId, setWorkflowCfgId] = useState(prefilledWorkflowCfgId);
  const [tags, setTags] = useState('');

  // Cron config
  const [cronExpression, setCronExpression] = useState('');
  const [timezone, setTimezone] = useState('UTC');

  // Webhook config
  const [webhookType, setWebhookType] = useState('');
  const [webhookSecret, setWebhookSecret] = useState<SecretEditorState>(EMPTY_SECRET_EDITOR);
  const [webhookEventTypes, setWebhookEventTypes] = useState('');
  const [webhookUrlPath, setWebhookUrlPath] = useState('');

  // Slack config
  const [slackSigningSecret, setSlackSigningSecret] = useState<SecretEditorState>(EMPTY_SECRET_EDITOR);
  const [slackEventTypes, setSlackEventTypes] = useState('');
  const [slackChannelIds, setSlackChannelIds] = useState('');
  const [slackBotUserId, setSlackBotUserId] = useState('');
  const [slackUrlPath, setSlackUrlPath] = useState('');
  const [secretEditorMode, setSecretEditorMode] = useState<Record<SecretFieldId, SecretEditorMode>>({
    webhookSecret: 'secretRef',
    slackSigningSecret: 'secretRef',
  });
  const [secretNameSearch, setSecretNameSearch] = useState<Record<SecretFieldId, string>>({
    webhookSecret: '',
    slackSigningSecret: '',
  });
  const [secretNameDropdownOpen, setSecretNameDropdownOpen] = useState<Record<SecretFieldId, boolean>>({
    webhookSecret: false,
    slackSigningSecret: false,
  });
  const [secretKeySearch, setSecretKeySearch] = useState<Record<SecretFieldId, string>>({
    webhookSecret: '',
    slackSigningSecret: '',
  });
  const [secretKeyDropdownOpen, setSecretKeyDropdownOpen] = useState<Record<SecretFieldId, boolean>>({
    webhookSecret: false,
    slackSigningSecret: false,
  });

  // Telegram config
  const [telegramEventTypes, setTelegramEventTypes] = useState('');
  const [telegramBotUserId, setTelegramBotUserId] = useState('');
  const [telegramUrlPath, setTelegramUrlPath] = useState('');

  // Instagram config
  const [instagramEventTypes, setInstagramEventTypes] = useState('');
  const [instagramVerifyToken, setInstagramVerifyToken] = useState('');
  const [instagramUrlPath, setInstagramUrlPath] = useState('');

  // Snapchat config
  const [snapchatEventTypes, setSnapchatEventTypes] = useState('');
  const [snapchatAppId, setSnapchatAppId] = useState('');
  const [snapchatUrlPath, setSnapchatUrlPath] = useState('');

  // WhatsApp config
  const [whatsappEventTypes, setWhatsappEventTypes] = useState('');
  const [whatsappVerifyToken, setWhatsappVerifyToken] = useState('');
  const [whatsappUrlPath, setWhatsappUrlPath] = useState('');

  // Entrypoint template
  const [staticData, setStaticData] = useState('');

  // Auto-generate URL path from trigger name
  const [urlPathManuallyEdited, setUrlPathManuallyEdited] = useState(false);
  const generateUrlPath = useCallback((triggerName: string): string => {
    const slug = triggerName
      .toLowerCase()
      .trim()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-|-$/g, '');
    return slug ? `/webhooks/${slug}` : '';
  }, []);

  // When name changes and user hasn't manually edited the path, auto-fill it
  useEffect(() => {
    if (urlPathManuallyEdited) return;
    const isWebhookType = triggerType === 'TRIGGER_TYPE_WEBHOOK' || triggerType === 'TRIGGER_TYPE_SLACK' ||
      triggerType === 'TRIGGER_TYPE_TELEGRAM' || triggerType === 'TRIGGER_TYPE_INSTAGRAM' || triggerType === 'TRIGGER_TYPE_SNAPCHAT' ||
      triggerType === 'TRIGGER_TYPE_WHATSAPP';
    if (!isWebhookType) return;
    const generated = generateUrlPath(name);
    if (triggerType === 'TRIGGER_TYPE_WEBHOOK') setWebhookUrlPath(generated);
    else if (triggerType === 'TRIGGER_TYPE_SLACK') setSlackUrlPath(generated);
    else if (triggerType === 'TRIGGER_TYPE_TELEGRAM') setTelegramUrlPath(generated);
    else if (triggerType === 'TRIGGER_TYPE_INSTAGRAM') setInstagramUrlPath(generated);
    else if (triggerType === 'TRIGGER_TYPE_SNAPCHAT') setSnapchatUrlPath(generated);
    else if (triggerType === 'TRIGGER_TYPE_WHATSAPP') setWhatsappUrlPath(generated);
  }, [name, triggerType, urlPathManuallyEdited, generateUrlPath]);

  // Reset manual edit flag when trigger type changes
  useEffect(() => {
    setUrlPathManuallyEdited(false);
  }, [triggerType]);

  // Config combobox state
  const [configSearch, setConfigSearch] = useState('');
  const [configDropdownOpen, setConfigDropdownOpen] = useState(false);
  const comboboxRef = useRef<HTMLDivElement>(null);

  // Type combobox state
  const [typeSearch, setTypeSearch] = useState('');
  const [typeDropdownOpen, setTypeDropdownOpen] = useState(false);
  const typeComboboxRef = useRef<HTMLDivElement>(null);
  const [helpExpanded, setHelpExpanded] = useState(true);

  useEffect(() => {
    fetchConfigurations();
    fetchSecrets();
  }, [fetchConfigurations, fetchSecrets]);

  // Load existing trigger data in edit mode
  useEffect(() => {
    if (!isEdit || !triggerId || loaded) return;
    (async () => {
      try {
        const resp = await getTrigger(triggerId) as any;
        const t: Trigger = resp.trigger;
        setName(t.name || '');
        setDescription(t.description || '');
        setTriggerType((t.type || 'TRIGGER_TYPE_CRON') as TriggerType);
        setWorkflowCfgId(t.workflowCfgId || '');
        setTags((t.tags || []).join(', '));

        if (t.cronConfig) {
          setCronExpression(t.cronConfig.cronExpression || '');
          setTimezone(t.cronConfig.timezone || 'UTC');
        }
        if (t.webhookConfig) {
          setWebhookType(t.webhookConfig.webhookType || '');
          setWebhookEventTypes((t.webhookConfig.eventTypes || []).join(', '));
          setWebhookUrlPath(t.webhookConfig.urlPath || '');
          const ws = secretValueToEditorState(t.webhookConfig.secret);
          setWebhookSecret(ws);
          if (ws.source === 'k8s_secret_ref') {
            setSecretEditorMode(prev => ({ ...prev, webhookSecret: 'secretRef' }));
          }
        }
        if (t.slackConfig) {
          setSlackEventTypes((t.slackConfig.eventTypes || []).join(', '));
          setSlackChannelIds((t.slackConfig.channelIds || []).join(', '));
          setSlackBotUserId(t.slackConfig.botUserId || '');
          setSlackUrlPath(t.slackConfig.urlPath || '');
          const ss = secretValueToEditorState(t.slackConfig.signingSecret);
          setSlackSigningSecret(ss);
          if (ss.source === 'k8s_secret_ref') {
            setSecretEditorMode(prev => ({ ...prev, slackSigningSecret: 'secretRef' }));
          }
        }
        if (t.telegramConfig) {
          setTelegramEventTypes((t.telegramConfig.eventTypes || []).join(', '));
          setTelegramBotUserId(t.telegramConfig.botUserId || '');
          setTelegramUrlPath(t.telegramConfig.urlPath || '');
        }
        if (t.instagramConfig) {
          setInstagramEventTypes((t.instagramConfig.eventTypes || []).join(', '));
          setInstagramVerifyToken(t.instagramConfig.verifyToken || '');
          setInstagramUrlPath(t.instagramConfig.urlPath || '');
        }
        if (t.snapchatConfig) {
          setSnapchatEventTypes((t.snapchatConfig.eventTypes || []).join(', '));
          setSnapchatAppId(t.snapchatConfig.snapAppId || '');
          setSnapchatUrlPath(t.snapchatConfig.urlPath || '');
        }
        if (t.whatsappConfig) {
          setWhatsappEventTypes((t.whatsappConfig.eventTypes || []).join(', '));
          setWhatsappVerifyToken(t.whatsappConfig.verifyToken || '');
          setWhatsappUrlPath(t.whatsappConfig.urlPath || '');
        }
        if (t.entrypointTemplate?.template) {
          setStaticData(JSON.stringify(t.entrypointTemplate.template, null, 2));
        }
        setUrlPathManuallyEdited(true); // Don't auto-generate over loaded path
        setLoaded(true);
      } catch {
        // error in Redux state
      }
    })();
  }, [isEdit, triggerId, loaded, getTrigger]);

  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (comboboxRef.current && !comboboxRef.current.contains(e.target as Node)) {
        setConfigDropdownOpen(false);
      }
      if (typeComboboxRef.current && !typeComboboxRef.current.contains(e.target as Node)) {
        setTypeDropdownOpen(false);
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  const filteredConfigs = useMemo(() => {
    if (!configSearch.trim()) return configurations;
    const q = configSearch.toLowerCase();
    return configurations.filter(
      (c) =>
        c.name.toLowerCase().includes(q) ||
        (c.id || '').toLowerCase().includes(q) ||
        (c.description || '').toLowerCase().includes(q)
    );
  }, [configurations, configSearch]);

  const filteredTypeOptions = useMemo(() => {
    if (!typeSearch.trim()) return TRIGGER_TYPE_OPTIONS;
    const q = typeSearch.toLowerCase();
    return TRIGGER_TYPE_OPTIONS.filter((o) => o.label.toLowerCase().includes(q));
  }, [typeSearch]);

  const selectedTypeLabel = useMemo(
    () => TRIGGER_TYPE_OPTIONS.find((o) => o.value === triggerType)?.label || '',
    [triggerType]
  );

  const selectedConfig = useMemo(
    () => configurations.find((c) => c.id === workflowCfgId),
    [configurations, workflowCfgId]
  );

  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [saving, setSaving] = useState(false);

  const validate = useCallback((): FieldErrors => {
    const errors: FieldErrors = {};

    if (!name.trim()) {
      errors.name = 'Name is required';
    }
    if (triggerType === 'TRIGGER_TYPE_CRON') {
      if (!cronExpression.trim()) {
        errors.cronExpression = 'Cron expression is required';
      }
    }

    if (triggerType === 'TRIGGER_TYPE_SLACK') {
      const err = validateSecretEditor(slackSigningSecret, true);
      if (err) {
        errors.slackSigningSecret = err;
      }
    }

    if (triggerType === 'TRIGGER_TYPE_WEBHOOK') {
      const err = validateSecretEditor(webhookSecret, false);
      if (err) {
        errors.webhookSecret = err;
      }
    }

    if (staticData.trim()) {
      try {
        JSON.parse(staticData);
      } catch {
        errors.staticData = 'Invalid JSON';
      }
    }

    return errors;
  }, [name, triggerType, cronExpression, slackSigningSecret, webhookSecret, staticData]);

  const handleSave = useCallback(async () => {
    setFormError(null);

    const errors = validate();
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) {
      return;
    }

    const trigger: Partial<Trigger> = {
      name: name.trim(),
      description: description.trim(),
      type: triggerType,
      tags: tags.trim() ? tags.split(',').map((t) => t.trim()).filter(Boolean) : [],
    };
    if (workflowCfgId.trim()) {
      trigger.workflowCfgId = workflowCfgId.trim();
    }

    // Type-specific config
    if (triggerType === 'TRIGGER_TYPE_CRON') {
      const config: CronTriggerConfig = {
        cronExpression: cronExpression.trim(),
        timezone: timezone.trim() || 'UTC',
      };
      trigger.cronConfig = config;
    } else if (triggerType === 'TRIGGER_TYPE_WEBHOOK') {
      const config: WebhookTriggerConfig = {
        webhookType: webhookType.trim(),
        eventTypes: webhookEventTypes.trim() ? webhookEventTypes.split(',').map((t) => t.trim()).filter(Boolean) : [],
        filterExpression: '',
        urlPath: webhookUrlPath.trim(),
      };
      const secret = buildSecretValue(webhookSecret);
      if (secret) {
        config.secret = secret;
      }
      trigger.webhookConfig = config;
    } else if (triggerType === 'TRIGGER_TYPE_SLACK') {
      const signingSecret = buildSecretValue(slackSigningSecret);
      const config: SlackTriggerConfig = {
        signingSecret: signingSecret || {},
        eventTypes: slackEventTypes.trim() ? slackEventTypes.split(',').map((t) => t.trim()).filter(Boolean) : [],
        channelIds: slackChannelIds.trim() ? slackChannelIds.split(',').map((t) => t.trim()).filter(Boolean) : [],
        botUserId: slackBotUserId.trim(),
        urlPath: slackUrlPath.trim(),
      };
      trigger.slackConfig = config;
    } else if (triggerType === 'TRIGGER_TYPE_TELEGRAM') {
      const config: TelegramTriggerConfig = {
        eventTypes: telegramEventTypes.trim() ? telegramEventTypes.split(',').map((t) => t.trim()).filter(Boolean) : [],
        botUserId: telegramBotUserId.trim(),
        urlPath: telegramUrlPath.trim(),
      };
      trigger.telegramConfig = config;
    } else if (triggerType === 'TRIGGER_TYPE_INSTAGRAM') {
      const config: InstagramTriggerConfig = {
        eventTypes: instagramEventTypes.trim() ? instagramEventTypes.split(',').map((t) => t.trim()).filter(Boolean) : [],
        verifyToken: instagramVerifyToken.trim(),
        urlPath: instagramUrlPath.trim(),
      };
      trigger.instagramConfig = config;
    } else if (triggerType === 'TRIGGER_TYPE_SNAPCHAT') {
      const config: SnapchatTriggerConfig = {
        eventTypes: snapchatEventTypes.trim() ? snapchatEventTypes.split(',').map((t) => t.trim()).filter(Boolean) : [],
        snapAppId: snapchatAppId.trim(),
        urlPath: snapchatUrlPath.trim(),
      };
      trigger.snapchatConfig = config;
    } else if (triggerType === 'TRIGGER_TYPE_WHATSAPP') {
      const config: WhatsAppTriggerConfig = {
        eventTypes: whatsappEventTypes.trim() ? whatsappEventTypes.split(',').map((t) => t.trim()).filter(Boolean) : [],
        verifyToken: whatsappVerifyToken.trim(),
        urlPath: whatsappUrlPath.trim(),
      };
      trigger.whatsappConfig = config;
    }

    // Entrypoint template
    if (staticData.trim()) {
      const parsed = JSON.parse(staticData);
      trigger.entrypointTemplate = { template: parsed, mappings: {} };
    }

    setSaving(true);
    try {
      if (isEdit && triggerId) {
        trigger.triggerId = triggerId;
        await updateTrigger(trigger);
        // When editing a trigger that targets a workflow, send the user back
        // to that workflow's editor so they see the updated trigger card.
        if (workflowCfgId) {
          navigate(PATHS.CONFIGURATION_EDIT(workflowCfgId));
        } else {
          navigate(PATHS.TRIGGER_DETAIL(triggerId));
        }
      } else {
        const created = await createTrigger(trigger);
        // Came in via /app/triggers/new?workflow_cfg_id=... — bounce back to
        // the workflow editor; otherwise stay on the trigger detail page.
        if (prefilledWorkflowCfgId) {
          navigate(PATHS.CONFIGURATION_EDIT(prefilledWorkflowCfgId));
        } else {
          navigate(PATHS.TRIGGER_DETAIL(created.triggerId));
        }
      }
    } catch (err: any) {
      setFormError(err.message || (isEdit ? 'Failed to update trigger' : 'Failed to create trigger'));
    } finally {
      setSaving(false);
    }
  }, [
    name, description, triggerType, workflowCfgId, tags, prefilledWorkflowCfgId,
    cronExpression, timezone,
    webhookType, webhookSecret, webhookEventTypes, webhookUrlPath,
    slackSigningSecret, slackEventTypes, slackChannelIds, slackBotUserId, slackUrlPath,
    telegramEventTypes, telegramBotUserId, telegramUrlPath,
    instagramEventTypes, instagramVerifyToken, instagramUrlPath,
    snapchatEventTypes, snapchatAppId, snapchatUrlPath,
    staticData, isEdit, triggerId, createTrigger, updateTrigger, navigate, validate,
  ]);

  const inputClass = (field?: string) => {
    const hasError = field && fieldErrors[field];
    return `w-full px-3 py-2 text-xs border rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none ${
      hasError ? 'border-red-400 bg-red-50' : 'border-slate-300'
    }`;
  };
  const labelClass = 'block text-xs font-medium text-slate-700 mb-1';
  const requiredStar = <span className="text-red-500 ml-0.5">*</span>;
  const fieldErrorMsg = (field: string) =>
    fieldErrors[field] ? <p className="mt-1 text-[10px] text-red-500">{fieldErrors[field]}</p> : null;

  const renderSecretInput = (
    fieldId: SecretFieldId,
    state: SecretEditorState,
    setState: Dispatch<SetStateAction<SecretEditorState>>,
    errorField: string,
    textPlaceholder: string,
  ) => {
    const selectedSecret = secrets.find((s) => s.name === state.k8sName);
    const availableKeys = selectedSecret?.keys ?? [];
    const nameQuery = secretNameSearch[fieldId];
    const keyQuery = secretKeySearch[fieldId];
    const filteredSecrets = !nameQuery.trim()
      ? secrets
      : secrets.filter((s) => `${s.name} ${s.keys.join(' ')}`.toLowerCase().includes(nameQuery.toLowerCase()));
    const filteredKeys = !keyQuery.trim()
      ? availableKeys
      : availableKeys.filter((k) => k.toLowerCase().includes(keyQuery.toLowerCase()));

    const clearError = () => setFieldErrors((prev) => ({ ...prev, [errorField]: '' }));

    const setAdvancedMode = () => setSecretEditorMode((prev) => ({ ...prev, [fieldId]: 'advanced' }));
    const setSecretPickerMode = () => {
      setSecretEditorMode((prev) => ({ ...prev, [fieldId]: 'secretRef' }));
      setState((prev) => ({ ...prev, source: 'k8s_secret_ref' }));
      clearError();
    };

    if (secretEditorMode[fieldId] === 'secretRef') {
      return (
        <div className="space-y-2">
          {secrets.length === 0 ? (
            <p className="text-[10px] text-slate-400">No managed secrets found. Use advanced mode for manual input.</p>
          ) : (
            <div className="space-y-2">
              <div className="relative">
                {state.k8sName && !secretNameDropdownOpen[fieldId] ? (
                  <button
                    type="button"
                    onClick={() => {
                      setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldId]: true }));
                      setSecretNameSearch((prev) => ({ ...prev, [fieldId]: '' }));
                    }}
                    className={`${inputClass(errorField)} flex items-center justify-between`}
                  >
                    <div className="truncate text-left">
                      <span className="text-slate-900">{state.k8sName}</span>
                      <span className="text-slate-400 ml-1.5">— {selectedSecret?.keys.length ?? 0} key{(selectedSecret?.keys.length ?? 0) !== 1 ? 's' : ''}</span>
                    </div>
                    <ChevronDown size={12} className="ml-2 text-slate-400 flex-shrink-0" />
                  </button>
                ) : (
                  <div className="relative">
                    <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                    <input
                      type="text"
                      value={nameQuery}
                      onChange={(e) => {
                        setSecretNameSearch((prev) => ({ ...prev, [fieldId]: e.target.value }));
                        setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldId]: true }));
                      }}
                      onFocus={() => setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldId]: true }))}
                      onBlur={() => setTimeout(() => {
                        setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldId]: false }));
                      }, 120)}
                      placeholder="Search secrets..."
                      autoComplete="off"
                      className={`${inputClass(errorField)} pl-8 pr-8`}
                    />
                    <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
                  </div>
                )}
                {secretNameDropdownOpen[fieldId] && (
                  <div className="absolute z-10 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                    {filteredSecrets.length > 0 ? (
                      filteredSecrets.map((secret) => (
                        <button
                          key={secret.name}
                          type="button"
                          onMouseDown={(e) => e.preventDefault()}
                          onClick={() => {
                            const nextKey = secret.keys.length === 1 ? secret.keys[0] : '';
                            setState((prev) => ({
                              ...prev,
                              source: 'k8s_secret_ref',
                              k8sName: secret.name,
                              k8sKey: nextKey,
                            }));
                            setSecretNameSearch((prev) => ({ ...prev, [fieldId]: '' }));
                            setSecretKeySearch((prev) => ({ ...prev, [fieldId]: '' }));
                            setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldId]: false }));
                            clearError();
                          }}
                          className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${secret.name === state.k8sName ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
                        >
                          <div className="text-xs font-medium text-slate-900">{secret.name}</div>
                          <div className="text-[10px] text-slate-400">{secret.keys.length} key{secret.keys.length !== 1 ? 's' : ''}</div>
                        </button>
                      ))
                    ) : (
                      <div className="px-3 py-4 text-center">
                        <p className="text-[10px] text-slate-400">No matching secrets</p>
                      </div>
                    )}
                  </div>
                )}
              </div>

              {state.k8sName ? (
                availableKeys.length > 0 ? (
                  <div className="relative">
                    {state.k8sKey && !secretKeyDropdownOpen[fieldId] ? (
                      <button
                        type="button"
                        onClick={() => {
                          setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldId]: true }));
                          setSecretKeySearch((prev) => ({ ...prev, [fieldId]: '' }));
                        }}
                        className={`${inputClass(errorField)} flex items-center justify-between`}
                      >
                        <span className="truncate text-left text-slate-900">{state.k8sKey}</span>
                        <ChevronDown size={12} className="ml-2 text-slate-400 flex-shrink-0" />
                      </button>
                    ) : (
                      <div className="relative">
                        <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                        <input
                          type="text"
                          value={keyQuery}
                          onChange={(e) => {
                            setSecretKeySearch((prev) => ({ ...prev, [fieldId]: e.target.value }));
                            setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldId]: true }));
                          }}
                          onFocus={() => setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldId]: true }))}
                          onBlur={() => setTimeout(() => {
                            setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldId]: false }));
                          }, 120)}
                          placeholder="Search secret keys..."
                          autoComplete="off"
                          className={`${inputClass(errorField)} pl-8 pr-8`}
                        />
                        <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
                      </div>
                    )}
                    {secretKeyDropdownOpen[fieldId] && (
                      <div className="absolute z-10 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                        {filteredKeys.length > 0 ? (
                          filteredKeys.map((key) => (
                            <button
                              key={key}
                              type="button"
                              onMouseDown={(e) => e.preventDefault()}
                              onClick={() => {
                                setState((prev) => ({ ...prev, source: 'k8s_secret_ref', k8sKey: key }));
                                setSecretKeySearch((prev) => ({ ...prev, [fieldId]: '' }));
                                setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldId]: false }));
                                clearError();
                              }}
                              className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${key === state.k8sKey ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
                            >
                              <div className="text-xs font-medium text-slate-900">{key}</div>
                            </button>
                          ))
                        ) : (
                          <div className="px-3 py-4 text-center">
                            <p className="text-[10px] text-slate-400">No matching keys</p>
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                ) : (
                  <input
                    type="text"
                    value={state.k8sKey}
                    onChange={(e) => {
                      setState((prev) => ({ ...prev, source: 'k8s_secret_ref', k8sKey: e.target.value }));
                      clearError();
                    }}
                    placeholder="Secret key"
                    className={inputClass(errorField)}
                  />
                )
              ) : null}
            </div>
          )}
          <button
            type="button"
            onClick={setAdvancedMode}
            className="text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
          >
            Use advanced secret input
          </button>
        </div>
      );
    }

    return (
      <div className="space-y-2">
        <select
          value={state.source}
          onChange={(e) => {
            const source = e.target.value as SecretSource;
            setState((prev) => {
              if (source === 'text') return { ...EMPTY_SECRET_EDITOR, source, text: prev.text };
              return {
                ...EMPTY_SECRET_EDITOR,
                source,
                k8sName: prev.k8sName,
                k8sKey: prev.k8sKey,
              };
            });
            clearError();
          }}
          className={inputClass(errorField)}
        >
          <option value="text">Inline Text</option>
          <option value="k8s_secret_ref">Managed Secret Reference</option>
        </select>
        {state.source === 'text' && (
          <input
            type="password"
            value={state.text}
            onChange={(e) => {
              setState((prev) => ({ ...prev, text: e.target.value }));
              clearError();
            }}
            placeholder={textPlaceholder}
            className={inputClass(errorField)}
          />
        )}
        {state.source === 'k8s_secret_ref' && (
          <>
            <input
              type="text"
              value={state.k8sName}
              onChange={(e) => {
                setState((prev) => ({ ...prev, k8sName: e.target.value }));
                clearError();
              }}
              placeholder="Secret name"
              className={inputClass(errorField)}
            />
            <input
              type="text"
              value={state.k8sKey}
              onChange={(e) => {
                setState((prev) => ({ ...prev, k8sKey: e.target.value }));
                clearError();
              }}
              placeholder="Secret key"
              className={inputClass(errorField)}
            />
          </>
        )}
        <button
          type="button"
          onClick={setSecretPickerMode}
          className="text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
        >
          Use secret picker
        </button>
      </div>
    );
  };

  return (
    <div className="space-y-6">
      {/* Back link */}
      <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(isEdit && triggerId ? PATHS.TRIGGER_DETAIL(triggerId) : PATHS.TRIGGERS)}>{isEdit ? 'Back to Trigger' : 'Back to Triggers'}</Button>

      {/* Header */}
      <div className="flex justify-between items-start">
        <div>
          <h1 className="text-xl font-bold text-slate-900">{isEdit ? 'Edit Trigger' : 'New Trigger'}</h1>
          <p className="mt-1 text-xs text-slate-500">{isEdit ? 'Update trigger configuration' : 'Create a new automated workflow trigger'}</p>
        </div>
        <Button icon={Save} onClick={handleSave} loading={saving} loadingText={isEdit ? 'Saving...' : 'Creating...'} disabled={loading}>{isEdit ? 'Save Changes' : 'Create Trigger'}</Button>
      </div>

      {/* Error messages */}
      {(formError || error) && <ErrorBanner message={(formError || error)!} />}

      {/* Form */}
      <div className="grid grid-cols-2 gap-6">
        {/* Left column: Basic info */}
        <div className="space-y-6">
          <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
            <h2 className="text-sm font-semibold text-slate-900 mb-4">Basic Information</h2>
            <div className="space-y-4">
              <div>
                <label className={labelClass}>Name{requiredStar}</label>
                <input type="text" value={name} onChange={(e) => { setName(e.target.value); setFieldErrors((p) => ({ ...p, name: '' })); }} placeholder="my-cron-trigger" className={inputClass('name')} />
                {fieldErrorMsg('name')}
              </div>
              <div>
                <label className={labelClass}>Description</label>
                <input type="text" value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Optional description" className={inputClass()} />
              </div>
              <div>
                <label className={labelClass}>Type{requiredStar}</label>
                <div ref={typeComboboxRef} className="relative">
                  {triggerType && !typeDropdownOpen ? (
                    <div className={`flex items-center justify-between ${inputClass()} cursor-pointer`} onClick={() => setTypeDropdownOpen(true)}>
                      <span className="text-slate-900">{selectedTypeLabel}</span>
                      <ChevronDown size={12} className="text-slate-400 flex-shrink-0" />
                    </div>
                  ) : (
                    <div className="relative">
                      <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                      <input
                        type="text"
                        value={typeSearch}
                        onChange={(e) => { setTypeSearch(e.target.value); setTypeDropdownOpen(true); }}
                        onFocus={() => setTypeDropdownOpen(true)}
                        placeholder="Search trigger types..."
                        className={`${inputClass()} pl-8 pr-8`}
                        autoComplete="off"
                      />
                      <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
                    </div>
                  )}
                  {typeDropdownOpen && (
                    <div className="absolute z-10 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                      {filteredTypeOptions.length > 0 ? (
                        filteredTypeOptions.map((opt) => (
                          <button
                            key={opt.value}
                            type="button"
                            onClick={() => {
                              setTriggerType(opt.value);
                              setTypeSearch('');
                              setTypeDropdownOpen(false);
                              setFieldErrors({});
                            }}
                            className={`w-full text-left px-3 py-2 text-xs hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${opt.value === triggerType ? 'bg-[var(--wf-primary-soft-bg)] font-medium' : ''}`}
                          >
                            {opt.label}
                          </button>
                        ))
                      ) : (
                        <div className="px-3 py-4 text-center">
                          <p className="text-[10px] text-slate-400">No matching trigger types</p>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              </div>
              <div>
                <label className={labelClass}>Service Configuration</label>
                <div ref={comboboxRef} className="relative">
                  {workflowCfgId && !configDropdownOpen ? (
                    <div className={`flex items-center justify-between ${inputClass('workflowCfgId')} cursor-pointer`} onClick={() => setConfigDropdownOpen(true)}>
                      <div className="truncate">
                        <span className="text-slate-900">{selectedConfig?.name || workflowCfgId}</span>
                        {selectedConfig && <span className="text-slate-400 ml-1.5">({selectedConfig.id})</span>}
                      </div>
                      <button
                        type="button"
                        onClick={(e) => { e.stopPropagation(); setWorkflowCfgId(''); setConfigSearch(''); setFieldErrors((p) => ({ ...p, workflowCfgId: '' })); }}
                        className="ml-2 text-slate-400 hover:text-slate-600 flex-shrink-0"
                      >
                        <X size={12} />
                      </button>
                    </div>
                  ) : (
                    <div className="relative">
                      <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                      <input
                        type="text"
                        value={configSearch}
                        onChange={(e) => { setConfigSearch(e.target.value); setConfigDropdownOpen(true); setFieldErrors((p) => ({ ...p, workflowCfgId: '' })); }}
                        onFocus={() => setConfigDropdownOpen(true)}
                        placeholder="Search configurations..."
                        className={`${inputClass('workflowCfgId')} pl-8 pr-8`}
                        autoComplete="off"
                      />
                      <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
                    </div>
                  )}
                  {configDropdownOpen && (
                    <div className="absolute z-10 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                      {filteredConfigs.length > 0 ? (
                        filteredConfigs.map((cfg) => (
                          <button
                            key={cfg.id}
                            type="button"
                            onClick={() => {
                              setWorkflowCfgId(cfg.id || '');
                              setConfigSearch('');
                              setConfigDropdownOpen(false);
                              setFieldErrors((p) => ({ ...p, workflowCfgId: '' }));
                            }}
                            className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${cfg.id === workflowCfgId ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
                          >
                            <div className="text-xs font-medium text-slate-900">{cfg.name}</div>
                            <div className="text-[10px] text-slate-400 font-mono truncate">{cfg.id}</div>
                          </button>
                        ))
                      ) : (
                        <div className="px-3 py-4 text-center">
                          <p className="text-[10px] text-slate-400">No configurations found</p>
                          {configSearch.trim() && (
                            <button
                              type="button"
                              onClick={() => {
                                setWorkflowCfgId(configSearch.trim());
                                setConfigSearch('');
                                setConfigDropdownOpen(false);
                                setFieldErrors((p) => ({ ...p, workflowCfgId: '' }));
                              }}
                              className="mt-2 text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)]"
                            >
                              Use "{configSearch.trim()}" as ID
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  )}
                </div>
                {fieldErrorMsg('workflowCfgId')}
              </div>
              <div>
                <label className={labelClass}>Tags</label>
                <input type="text" value={tags} onChange={(e) => setTags(e.target.value)} placeholder="tag1, tag2, tag3" className={inputClass()} />
                <p className="mt-1 text-[10px] text-slate-400">Comma-separated</p>
              </div>
            </div>
          </div>
        </div>

        {/* Right column: Type-specific config + entrypoint */}
        <div className="space-y-6">
          {/* Type-specific config */}
          <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
            <h2 className="text-sm font-semibold text-slate-900 mb-4">
              {selectedTypeLabel} Configuration
            </h2>

            {/* Integration help card */}
            {TRIGGER_TYPE_HELP[triggerType] && (
              <div className="mb-4 border border-blue-100 rounded-lg bg-blue-50/50 overflow-hidden">
                <button
                  type="button"
                  onClick={() => setHelpExpanded(!helpExpanded)}
                  className="w-full flex items-center justify-between px-3 py-2 text-left hover:bg-blue-50 transition-colors"
                >
                  <span className="text-[11px] font-medium text-blue-700">Getting started</span>
                  <ChevronRight size={12} className={`text-blue-400 transition-transform ${helpExpanded ? 'rotate-90' : ''}`} />
                </button>
                {helpExpanded && (
                  <div className="px-3 pb-3 space-y-2">
                    <p className="text-[11px] text-slate-600">{TRIGGER_TYPE_HELP[triggerType].summary}</p>
                    <ol className="space-y-1 pl-4 list-decimal">
                      {TRIGGER_TYPE_HELP[triggerType].setupSteps.map((step, i) => (
                        <li key={i} className="text-[10px] text-slate-500">{step}</li>
                      ))}
                    </ol>
                    {TRIGGER_TYPE_HELP[triggerType].entrypointFields && (
                      <div className="mt-1">
                        <p className="text-[10px] font-medium text-slate-600 mb-1">Entrypoint fields (use in service input_mappings as <code className="bg-slate-100 px-0.5 rounded">entry.&lt;field&gt;</code>):</p>
                        <div className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
                          {TRIGGER_TYPE_HELP[triggerType].entrypointFields!.map((f) => (
                            <><code key={f.name} className="text-[10px] text-indigo-600 bg-indigo-50 px-1 rounded">{f.name}</code><span className="text-[10px] text-slate-500">{f.desc}</span></>
                          ))}
                        </div>
                      </div>
                    )}
                    <a
                      href={TRIGGER_TYPE_HELP[triggerType].docUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1 text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
                    >
                      {TRIGGER_TYPE_HELP[triggerType].docLabel}
                      <ExternalLink size={10} />
                    </a>
                  </div>
                )}
              </div>
            )}

            <div className="space-y-4">
              {triggerType === 'TRIGGER_TYPE_CRON' && (
                <>
                  <div>
                    <label className={labelClass}>Cron Expression{requiredStar}</label>
                    <input type="text" value={cronExpression} onChange={(e) => { setCronExpression(e.target.value); setFieldErrors((p) => ({ ...p, cronExpression: '' })); }} placeholder="0 9 * * MON-FRI" className={inputClass('cronExpression')} />
                    <p className="mt-1 text-[10px] text-slate-400">Format: minute hour day-of-month month day-of-week</p>
                    {fieldErrorMsg('cronExpression')}
                  </div>
                  <div>
                    <label className={labelClass}>Timezone</label>
                    <input type="text" value={timezone} onChange={(e) => setTimezone(e.target.value)} placeholder="America/New_York" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">IANA timezone (defaults to UTC)</p>
                  </div>
                </>
              )}
              {triggerType === 'TRIGGER_TYPE_WEBHOOK' && (
                <>
                  <div>
                    <label className={labelClass}>Webhook Type</label>
                    <input type="text" value={webhookType} onChange={(e) => setWebhookType(e.target.value)} placeholder="github" className={inputClass()} />
                  </div>
                  <div>
                    <label className={labelClass}>Secret</label>
                    {renderSecretInput(
                      'webhookSecret',
                      webhookSecret,
                      setWebhookSecret,
                      'webhookSecret',
                      'webhook-secret',
                    )}
                    {fieldErrorMsg('webhookSecret')}
                  </div>
                  <div>
                    <label className={labelClass}>Event Types</label>
                    <input type="text" value={webhookEventTypes} onChange={(e) => setWebhookEventTypes(e.target.value)} placeholder="push, pull_request" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Comma-separated</p>
                  </div>
                  <div>
                    <label className={labelClass}>URL Path</label>
                    <input type="text" value={webhookUrlPath} onChange={(e) => { setWebhookUrlPath(e.target.value); setUrlPathManuallyEdited(true); }} placeholder="/webhooks/github" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Auto-generated from name. The full webhook URL will be shown after creation.</p>
                  </div>
                </>
              )}
              {triggerType === 'TRIGGER_TYPE_SLACK' && (
                <>
                  <div>
                    <label className={labelClass}>Signing Secret{requiredStar}</label>
                    {renderSecretInput(
                      'slackSigningSecret',
                      slackSigningSecret,
                      setSlackSigningSecret,
                      'slackSigningSecret',
                      'slack-signing-secret',
                    )}
                    {fieldErrorMsg('slackSigningSecret')}
                  </div>
                  <div>
                    <label className={labelClass}>Event Types</label>
                    <input type="text" value={slackEventTypes} onChange={(e) => setSlackEventTypes(e.target.value)} placeholder="app_mention, message.channels, message.im" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Comma-separated. Leave empty to accept all events. <a href="https://api.slack.com/events" target="_blank" rel="noopener noreferrer" className="text-[var(--wf-accent)] hover:underline">Event types reference</a></p>
                  </div>
                  <div>
                    <label className={labelClass}>Channel IDs</label>
                    <input type="text" value={slackChannelIds} onChange={(e) => setSlackChannelIds(e.target.value)} placeholder="C01234567, C89012345" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Optional. Only process events from these channels</p>
                  </div>
                  <div>
                    <label className={labelClass}>Bot User ID</label>
                    <input type="text" value={slackBotUserId} onChange={(e) => setSlackBotUserId(e.target.value)} placeholder="U01AB2CDEFG" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Optional. Filters out the bot's own messages to prevent echo loops. Get this from your Slack app's auth.test response or App Home page.</p>
                  </div>
                  <div>
                    <label className={labelClass}>URL Path</label>
                    <input type="text" value={slackUrlPath} onChange={(e) => { setSlackUrlPath(e.target.value); setUrlPathManuallyEdited(true); }} placeholder="/webhooks/slack" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Auto-generated from name. The full webhook URL will be shown after creation.</p>
                  </div>
                </>
              )}
              {triggerType === 'TRIGGER_TYPE_TELEGRAM' && (
                <>
                  <div>
                    <label className={labelClass}>Event Types</label>
                    <input type="text" value={telegramEventTypes} onChange={(e) => setTelegramEventTypes(e.target.value)} placeholder="message, callback_query, inline_query" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Comma-separated. Leave empty to accept all updates. <a href="https://core.telegram.org/bots/api#update" target="_blank" rel="noopener noreferrer" className="text-[var(--wf-accent)] hover:underline">Update types reference</a></p>
                  </div>
                  <div>
                    <label className={labelClass}>Bot User ID</label>
                    <input type="text" value={telegramBotUserId} onChange={(e) => setTelegramBotUserId(e.target.value)} placeholder="123456789" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Optional. Filters out the bot's own messages to prevent loops</p>
                  </div>
                  <div>
                    <label className={labelClass}>URL Path</label>
                    <input type="text" value={telegramUrlPath} onChange={(e) => { setTelegramUrlPath(e.target.value); setUrlPathManuallyEdited(true); }} placeholder="/webhooks/telegram" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Auto-generated from name. The full webhook URL will be shown after creation.</p>
                  </div>
                </>
              )}
              {triggerType === 'TRIGGER_TYPE_INSTAGRAM' && (
                <>
                  <div>
                    <label className={labelClass}>Event Types</label>
                    <input type="text" value={instagramEventTypes} onChange={(e) => setInstagramEventTypes(e.target.value)} placeholder="messages, messaging_postbacks, comments" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Comma-separated. Leave empty to accept all events. <a href="https://developers.facebook.com/docs/instagram-platform/webhooks/subscriptions" target="_blank" rel="noopener noreferrer" className="text-[var(--wf-accent)] hover:underline">Subscription fields reference</a></p>
                  </div>
                  <div>
                    <label className={labelClass}>Verify Token</label>
                    <input type="text" value={instagramVerifyToken} onChange={(e) => setInstagramVerifyToken(e.target.value)} placeholder="my-custom-verify-token" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Must match the token you enter in the Facebook App webhook configuration</p>
                  </div>
                  <div>
                    <label className={labelClass}>URL Path</label>
                    <input type="text" value={instagramUrlPath} onChange={(e) => { setInstagramUrlPath(e.target.value); setUrlPathManuallyEdited(true); }} placeholder="/webhooks/instagram" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Auto-generated from name. The full webhook URL will be shown after creation.</p>
                  </div>
                </>
              )}
              {triggerType === 'TRIGGER_TYPE_SNAPCHAT' && (
                <>
                  <div>
                    <label className={labelClass}>Event Types</label>
                    <input type="text" value={snapchatEventTypes} onChange={(e) => setSnapchatEventTypes(e.target.value)} placeholder="PURCHASE, SIGN_UP, ADD_CART, PAGE_VIEW" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Comma-separated. Leave empty to accept all events. <a href="https://developers.snap.com/api/marketing-api/Conversions-API/Parameters" target="_blank" rel="noopener noreferrer" className="text-[var(--wf-accent)] hover:underline">Event types reference</a></p>
                  </div>
                  <div>
                    <label className={labelClass}>Snap App ID</label>
                    <input type="text" value={snapchatAppId} onChange={(e) => setSnapchatAppId(e.target.value)} placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Optional. Only process events from this app</p>
                  </div>
                  <div>
                    <label className={labelClass}>URL Path</label>
                    <input type="text" value={snapchatUrlPath} onChange={(e) => { setSnapchatUrlPath(e.target.value); setUrlPathManuallyEdited(true); }} placeholder="/webhooks/snapchat" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Auto-generated from name. The full webhook URL will be shown after creation.</p>
                  </div>
                </>
              )}
              {triggerType === 'TRIGGER_TYPE_WHATSAPP' && (
                <>
                  <div>
                    <label className={labelClass}>Event Types</label>
                    <input type="text" value={whatsappEventTypes} onChange={(e) => setWhatsappEventTypes(e.target.value)} placeholder="messages, statuses" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Comma-separated. Leave empty to accept all events. <a href="https://developers.facebook.com/docs/whatsapp/cloud-api/webhooks/components" target="_blank" rel="noopener noreferrer" className="text-[var(--wf-accent)] hover:underline">Webhook fields reference</a></p>
                  </div>
                  <div>
                    <label className={labelClass}>Verify Token</label>
                    <input type="text" value={whatsappVerifyToken} onChange={(e) => setWhatsappVerifyToken(e.target.value)} placeholder="my-custom-verify-token" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Must match the token you enter in the Facebook App webhook configuration</p>
                  </div>
                  <div>
                    <label className={labelClass}>URL Path</label>
                    <input type="text" value={whatsappUrlPath} onChange={(e) => { setWhatsappUrlPath(e.target.value); setUrlPathManuallyEdited(true); }} placeholder="/webhooks/whatsapp" className={inputClass()} />
                    <p className="mt-1 text-[10px] text-slate-400">Auto-generated from name. The full webhook URL will be shown after creation.</p>
                  </div>
                </>
              )}
            </div>
          </div>

          {/* Entrypoint template */}
          <div className={`bg-white rounded-xl shadow-sm border overflow-hidden ${fieldErrors.staticData ? 'border-red-400' : 'border-slate-200'}`}>
            <div className="px-4 py-3 border-b border-slate-200 bg-slate-50">
              <h2 className="text-xs font-semibold text-slate-700">Entrypoint Template (optional)</h2>
              <p className="text-[10px] text-slate-400 mt-0.5">Static data JSON passed to the service entrypoint</p>
            </div>
            <div className="border-t border-slate-200">
              <Editor
                height="200px"
                defaultLanguage="json"
                value={staticData}
                onChange={(value) => { setStaticData(value || ''); setFieldErrors((p) => ({ ...p, staticData: '' })); }}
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
            {fieldErrors.staticData && (
              <div className="px-4 py-2 bg-red-50 border-t border-red-200">
                <p className="text-[10px] text-red-500">{fieldErrors.staticData}</p>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};

export default CreateTriggerPage;
