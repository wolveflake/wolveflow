import { useState, useCallback, useRef, useEffect, useMemo } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft, Save, Plus, X, Search, ChevronDown, Trash2, ExternalLink, ChevronRight } from 'lucide-react';
import { Button, ErrorBanner } from '../components/common';
import { useProcessors } from '../hooks/useProcessors';
import { useSecrets } from '../hooks/useSecrets';
import { SchemaEditor, rowsToSchema, schemaToRows } from '../components/common/SchemaEditor';
import { DomainSelect } from '../components/common/DomainSelect';
import type { Processor, Lambda } from '../types/processor';
import type { SecretValue } from '../types/trigger';
import { getIntegration } from '../integrations/registry';
import { PATHS } from '../routes/paths';

type ProcessorType =
  | 'http'
  | 'delayed'
  | 'chatgpt'
  | 'slack'
  | 'telegram'
  | 'pong'
  | 'dropbox'
  | 'instagram_poster'
  | 'ai_router';

// Integration-typed processor types. These save as IntegrationProcessor
// (with lazy refresh) rather than HttpProcessor.
const INTEGRATION_PROCESSOR_TYPES: ReadonlySet<ProcessorType> = new Set([
  'dropbox',
  'instagram_poster',
  'ai_router',
] satisfies ProcessorType[]);

const isIntegrationType = (type: ProcessorType): boolean =>
  INTEGRATION_PROCESSOR_TYPES.has(type);

interface ProcessorTypeOption {
  value: ProcessorType;
  label: string;
  description: string;
}

const PROCESSOR_TYPE_OPTIONS: ProcessorTypeOption[] = [
  { value: 'http', label: 'HTTP', description: 'Calls HTTP lambda endpoints' },
  { value: 'delayed', label: 'Delayed', description: 'Waits for a duration before completing' },
  { value: 'dropbox', label: 'Dropbox', description: 'List/download files (token + auto-refresh)' },
  { value: 'instagram_poster', label: 'Instagram (Post)', description: 'Publish image to IG feed (token + auto-refresh)' },
  { value: 'ai_router', label: 'AI Router', description: 'Select a named workflow branch with OpenAI or Anthropic' },
  { value: 'chatgpt', label: 'ChatGPT', description: 'OpenAI ChatGPT lambda' },
  { value: 'slack', label: 'Slack', description: 'Slack messaging lambda' },
  { value: 'telegram', label: 'Telegram', description: 'Telegram messaging lambda' },
  { value: 'pong', label: 'Pong (Demo)', description: 'Echoes "Pong: <message>" after an optional delay — for demos' },
];

const LAMBDA_URL_PATTERNS: Record<string, ProcessorType> = {
  '/v1/chatgpt/lambda': 'chatgpt',
  '/v1/slack/lambda': 'slack',
  '/v1/telegram/lambda': 'telegram',
  '/v1/pong/lambda': 'pong',
};

const isLambdaType = (type: ProcessorType) =>
  type === 'chatgpt' || type === 'slack' || type === 'telegram' || type === 'pong';

// Internal cluster URLs for pre-defined lambda services.
// Event processors call these directly (no auth needed).
const LAMBDA_INTERNAL_URLS: Record<string, string> = {
  chatgpt: 'http://chatgpt:9080/v1/chatgpt/lambda',
  slack: 'http://slack:9080/v1/slack/lambda',
  telegram: 'http://telegram:9080/v1/telegram/lambda',
  pong: 'http://pong:9080/v1/pong/lambda',
};

type SchemaRow = { name: string; type: string; required: boolean; description: string };
type SecretSource = 'text' | 'k8sSecretRef';
type SecretEditorMode = 'secretRef' | 'advanced';

const LAMBDA_DEFAULTS: Record<string, {
  urlSuffix: string;
  defaultMaxExecutionTimeMs: number;
  defaultConfigurationValues: Record<string, unknown>;
  inputSchema: SchemaRow[];
  outputSchema: SchemaRow[];
  configuration: SchemaRow[];
  documentation: string;
}> = {
  chatgpt: {
    urlSuffix: '/v1/chatgpt/lambda',
    defaultMaxExecutionTimeMs: 60000,
    defaultConfigurationValues: {
      api_url: 'https://api.openai.com/v1/chat/completions',
      timeout_ms: 60000,
      default_model: 'gpt-4',
    },
    inputSchema: [
      { name: 'prompt', type: 'string', required: false, description: 'The prompt to send to ChatGPT (overridden by config prompt if set)' },
      { name: 'messages', type: 'array', required: false, description: 'Array of message objects for multi-turn conversations' },
      { name: 'model', type: 'string', required: false, description: 'Model to use (e.g., gpt-4)' },
      { name: 'temperature', type: 'number', required: false, description: 'Sampling temperature (0-2)' },
      { name: 'max_tokens', type: 'number', required: false, description: 'Maximum tokens in response' },
      { name: 'system_prompt', type: 'string', required: false, description: 'System prompt (overridden by config system_prompt if set)' },
    ],
    outputSchema: [
      { name: 'success', type: 'boolean', required: true, description: 'Whether the request succeeded' },
      { name: 'content', type: 'string', required: false, description: 'Response content from ChatGPT' },
      { name: 'model', type: 'string', required: false, description: 'Model used for the response' },
      { name: 'total_tokens', type: 'number', required: false, description: 'Total tokens used' },
      { name: 'prompt_tokens', type: 'number', required: false, description: 'Tokens in the prompt' },
      { name: 'completion_tokens', type: 'number', required: false, description: 'Tokens in the completion' },
      { name: 'finish_reason', type: 'string', required: false, description: 'Reason the response finished' },
      { name: 'error', type: 'string', required: false, description: 'Error message if request failed' },
    ],
    configuration: [
      { name: 'api_key', type: 'secret', required: true, description: 'OpenAI API key' },
      { name: 'prompt', type: 'text', required: false, description: 'Fixed prompt template. When set, overrides the input prompt. Use for static instructions like "Summarize this message" or "Translate to Spanish".' },
      { name: 'system_prompt', type: 'text', required: false, description: 'System prompt. When set, overrides the input system_prompt.' },
      { name: 'api_url', type: 'string', required: false, description: 'Custom API URL (default: https://api.openai.com)' },
      { name: 'timeout_ms', type: 'number', required: false, description: 'Request timeout in milliseconds' },
      { name: 'default_model', type: 'string', required: false, description: 'Default model to use (e.g., gpt-4)' },
      { name: 'organization', type: 'string', required: false, description: 'OpenAI organization ID' },
    ],
    documentation: 'ChatGPT processor for OpenAI API integration. Config prompt/system_prompt override input values when set.',
  },
  slack: {
    urlSuffix: '/v1/slack/lambda',
    defaultMaxExecutionTimeMs: 30000,
    defaultConfigurationValues: {
      api_url: 'https://slack.com/api/chat.postMessage',
      timeout_ms: 30000,
    },
    inputSchema: [
      { name: 'message', type: 'string', required: true, description: 'Message text to send' },
      { name: 'channel', type: 'string', required: true, description: 'Slack channel ID or name' },
      { name: 'thread_ts', type: 'string', required: false, description: 'Thread timestamp for replies' },
    ],
    outputSchema: [
      { name: 'success', type: 'boolean', required: true, description: 'Whether the message was sent successfully' },
      { name: 'ts', type: 'string', required: false, description: 'Timestamp of the sent message' },
      { name: 'channel', type: 'string', required: false, description: 'Channel the message was sent to' },
      { name: 'error', type: 'string', required: false, description: 'Error message if send failed' },
    ],
    configuration: [
      { name: 'token', type: 'secret', required: true, description: 'Slack Bot OAuth token' },
      { name: 'api_url', type: 'string', required: false, description: 'Custom Slack API URL' },
      { name: 'timeout_ms', type: 'number', required: false, description: 'Request timeout in milliseconds' },
    ],
    documentation: 'Slack processor for sending messages to Slack channels via the Slack API.',
  },
  telegram: {
    urlSuffix: '/v1/telegram/lambda',
    defaultMaxExecutionTimeMs: 30000,
    defaultConfigurationValues: {
      api_url: 'https://api.telegram.org',
      timeout_ms: 30000,
    },
    inputSchema: [
      { name: 'message', type: 'string', required: true, description: 'Message text to send' },
      { name: 'chat_id', type: 'string', required: true, description: 'Telegram chat ID' },
      { name: 'reply_to_message_id', type: 'number', required: false, description: 'Message ID to reply to' },
      { name: 'parse_mode', type: 'string', required: false, description: 'Parse mode (HTML, Markdown, MarkdownV2)' },
      { name: 'disable_notification', type: 'boolean', required: false, description: 'Send silently without notification' },
    ],
    outputSchema: [
      { name: 'success', type: 'boolean', required: true, description: 'Whether the message was sent successfully' },
      { name: 'message_id', type: 'number', required: false, description: 'ID of the sent message' },
      { name: 'chat_id', type: 'number', required: false, description: 'Chat ID the message was sent to' },
      { name: 'error', type: 'string', required: false, description: 'Error message if send failed' },
    ],
    configuration: [
      { name: 'token', type: 'secret', required: true, description: 'Telegram Bot API token' },
      { name: 'api_url', type: 'string', required: false, description: 'Custom Telegram API URL' },
      { name: 'timeout_ms', type: 'number', required: false, description: 'Request timeout in milliseconds' },
    ],
    documentation: 'Telegram processor for sending messages via the Telegram Bot API.',
  },
  pong: {
    urlSuffix: '/v1/pong/lambda',
    // Generous ceiling so demo delays (capped at 5 min by the lambda) never
    // hit the executor timeout before the sleep completes.
    defaultMaxExecutionTimeMs: 600000,
    defaultConfigurationValues: {
      delay_ms: 1000,
    },
    inputSchema: [
      { name: 'message', type: 'string', required: false, description: 'Message to echo. Output is "Pong: <message>".' },
      { name: 'delay_ms', type: 'number', required: false, description: 'Optional per-run delay (ms) before responding. Overrides the processor delay when set.' },
    ],
    outputSchema: [
      { name: 'message', type: 'string', required: true, description: 'The echoed message: "Pong: <message>".' },
      { name: 'slept_ms', type: 'number', required: false, description: 'How long the lambda slept before responding (ms).' },
    ],
    configuration: [
      { name: 'delay_ms', type: 'number', required: false, description: 'Delay in milliseconds to sleep before responding. Use to make a step visibly stay "in progress" during live demos (capped at 5 min).' },
    ],
    documentation: 'Pong demo processor. Echoes "Pong: <message>" after an optional delay — no external calls, no credentials. Handy for staging live workflow executions in the Run dashboard without implementing real lambdas.',
  },
  // ============================================================================
  // IntegrationProcessor types — saved as IntegrationProcessor (not HttpProcessor).
  // The lambda URL comes from the backend registry; urlSuffix is informational.
  // Configuration shape mirrors web/src/integrations/registry.ts.
  // ============================================================================
  ai_router: {
    urlSuffix: '/v1/ai_router/lambda',
    defaultMaxExecutionTimeMs: 30000,
    defaultConfigurationValues: {
      provider: 'openai',
      model: 'gpt-4.1-mini',
      instruction: 'Select the single best route for the input. Continue when no configured route applies.',
      default_route: 'continue',
      routes: [{ name: 'continue', description: 'Use when no specialized branch applies.' }],
    },
    inputSchema: [
      { name: 'prompt', type: 'string', required: false, description: 'Text to classify and route.' },
      { name: 'messages', type: 'array', required: false, description: 'Optional conversation messages; takes precedence over prompt.' },
      { name: 'context', type: 'object', required: false, description: 'Opaque data available to the routing decision.' },
    ],
    outputSchema: [
      { name: 'route', type: 'string', required: true, description: 'Selected route name or continue.' },
      { name: 'continued', type: 'boolean', required: true, description: 'Whether the selected branch is named continue.' },
      { name: 'reason', type: 'string', required: false, description: 'Short model justification.' },
      { name: 'provider', type: 'string', required: false, description: 'AI provider used for the routing decision.' },
      { name: 'model', type: 'string', required: false, description: 'Model used for the routing decision.' },
      { name: 'input', type: 'object', required: false, description: 'Original mapped input.' },
      { name: 'error', type: 'string', required: false, description: 'Fallback reason when routing could not complete normally.' },
    ],
    configuration: [
      { name: 'provider', type: 'string', required: true, description: 'AI provider used for routing.' },
      { name: 'model', type: 'string', required: false, description: 'Provider-specific model used for routing.' },
      { name: 'instruction', type: 'text', required: true, description: 'Routing policy applied to every decision.' },
      { name: 'routes', type: 'array', required: true, description: 'Named branches and guidance describing when each should be selected.' },
      { name: 'default_route', type: 'string', required: false, description: 'Fallback branch name. Defaults to continue.' },
      { name: 'api_key', type: 'secret', required: true, description: 'API key for the selected provider.' },
    ],
    documentation: 'Agentic router that owns a reusable branch catalog and selects one branch for the workflow to follow.',
  },
  dropbox: {
    urlSuffix: '/v1/dropbox/lambda',
    defaultMaxExecutionTimeMs: 30000,
    defaultConfigurationValues: {},
    inputSchema: [
      { name: 'operation', type: 'string', required: true, description: 'Operation: list_folder | get_temporary_link | list_folder_with_links' },
      { name: 'path', type: 'string', required: false, description: 'Folder or file path (empty = root)' },
      { name: 'images_only', type: 'boolean', required: false, description: 'Filter to image files only (jpg, jpeg, png, webp)' },
    ],
    outputSchema: [
      { name: 'files', type: 'array', required: false, description: 'List of file entries: {file_id, name, path, size, server_modified_ms, is_image, url}' },
      { name: 'url', type: 'string', required: false, description: 'Temporary download URL (for get_temporary_link)' },
      { name: 'file', type: 'object', required: false, description: 'File metadata (for get_temporary_link)' },
    ],
    configuration: [
      { name: 'access_token', type: 'secret', required: true, description: 'Dropbox short-lived access token (4hr expiry). Generate via App Console.' },
      { name: 'refresh_token', type: 'secret', required: false, description: 'Dropbox refresh token. Required for auto-refresh.' },
      { name: 'client_id', type: 'secret', required: false, description: 'Dropbox app key. Required for auto-refresh.' },
      { name: 'client_secret', type: 'secret', required: false, description: 'Dropbox app secret. Required for auto-refresh.' },
    ],
    documentation: 'Dropbox connector. Reads access_token from secret_configuration_values; auto-refreshes when refresh_token + client_id + client_secret are provided.',
  },
  instagram_poster: {
    urlSuffix: '/v1/instagram_poster/lambda',
    defaultMaxExecutionTimeMs: 60000,
    defaultConfigurationValues: {},
    inputSchema: [
      { name: 'image_url', type: 'string', required: false, description: 'Public URL of single image to post' },
      { name: 'caption', type: 'string', required: false, description: 'Caption text for the post' },
      { name: 'files', type: 'array', required: false, description: 'Batch: list of {url, name} entries to post sequentially' },
    ],
    outputSchema: [
      { name: 'success', type: 'boolean', required: true, description: 'Whether the post(s) succeeded' },
      { name: 'media_id', type: 'string', required: false, description: 'Instagram media ID of the published post (single-image path)' },
      { name: 'ig_user_id', type: 'string', required: false, description: 'IG user ID the post was made under' },
      { name: 'posts', type: 'array', required: false, description: 'Per-file outcomes (batch path): [{image_url, caption, success, media_id, error}]' },
      { name: 'error', type: 'string', required: false, description: 'Error message on failure' },
    ],
    configuration: [
      { name: 'ig_user_id', type: 'string', required: true, description: 'Instagram Business/Creator account ID (numeric)' },
      { name: 'access_token', type: 'secret', required: true, description: 'Instagram long-lived access token (~60 day expiry). Generate via Graph API Explorer.' },
    ],
    documentation: 'Instagram Poster connector. Reads access_token + ig_user_id from processor config; auto-refreshes the long-lived token via the Meta Graph refresh endpoint.',
  },
};

const PROCESSOR_TYPE_HELP: Record<string, { summary: string; tips: string[]; docUrl: string; docLabel: string }> = {
  http: {
    summary: 'Calls one or more HTTP endpoints (lambdas) to process workflow step data.',
    tips: [
      'Add multiple lambdas with weights for load balancing or A/B testing',
      'Set max retries for transient failure recovery',
      'Execution time limit prevents runaway requests',
    ],
    docUrl: 'https://developer.mozilla.org/en-US/docs/Web/HTTP/Overview',
    docLabel: 'HTTP Overview',
  },
  delayed: {
    summary: 'Pauses the workflow for a specified duration before moving to the next step.',
    tips: [
      'Duration is in milliseconds (e.g., 60000 = 1 minute)',
      'Useful for rate limiting, polling intervals, or scheduled delays',
      'The workflow engine persists the timer — safe across restarts',
    ],
    docUrl: '',
    docLabel: '',
  },
  chatgpt: {
    summary: 'Sends prompts to OpenAI\'s ChatGPT and returns AI-generated responses.',
    tips: [
      'Get your API key from platform.openai.com/api-keys',
      'The api_key config field should use a Kubernetes secret in production',
      'Supports multi-turn conversations via the messages input field',
    ],
    docUrl: 'https://platform.openai.com/docs/api-reference/chat',
    docLabel: 'OpenAI Chat API Reference',
  },
  slack: {
    summary: 'Sends messages to Slack channels or threads via the Slack API.',
    tips: [
      'Create a Slack App and install it to your workspace at api.slack.com/apps',
      'The bot token (xoxb-...) goes in the token config field',
      'Use channel IDs (C01234567) not channel names for reliability',
    ],
    docUrl: 'https://api.slack.com/methods/chat.postMessage',
    docLabel: 'Slack chat.postMessage API',
  },
  telegram: {
    summary: 'Sends messages to Telegram chats via the Telegram Bot API.',
    tips: [
      'Create a bot via @BotFather and save the token',
      'Get the chat_id by sending a message to the bot and calling /getUpdates',
      'Supports Markdown, MarkdownV2, and HTML formatting via parse_mode',
    ],
    docUrl: 'https://core.telegram.org/bots/api#sendmessage',
    docLabel: 'Telegram sendMessage API',
  },
  pong: {
    summary: 'Echoes "Pong: <message>" after an optional delay. A no-op demo lambda for staging live executions in the Run dashboard.',
    tips: [
      'Set delay_ms in configuration to make a step visibly stay "in progress" (e.g. 5000 = 5s).',
      'Override the delay per-run by mapping a delay_ms input field.',
      'No credentials needed — pure echo + sleep. Delay is capped at 5 minutes.',
    ],
    docUrl: '',
    docLabel: '',
  },
  dropbox: {
    summary: 'Lists files in a Dropbox folder or returns Instagram-compatible download URLs. Tokens are user-supplied and auto-refresh.',
    tips: [
      'Generate a short-lived access token via the Dropbox App Console (Settings → Generated access token).',
      'For auto-refresh, paste your app key + secret + refresh_token from the OAuth flow with token_access_type=offline.',
      'Default operation is list_folder_with_links — perfect for the Dropbox → Instagram demo.',
    ],
    docUrl: 'https://www.dropbox.com/developers/apps',
    docLabel: 'Dropbox App Console',
  },
  instagram_poster: {
    summary: 'Publishes images to an Instagram Business/Creator account via the Graph API Content Publishing flow.',
    tips: [
      'Generate a long-lived access token (~60 day expiry) via Graph API Explorer.',
      'Find your ig_user_id at /me/accounts → instagram_business_account.',
      'Lazy refresh hits /refresh_access_token automatically when tokens are within 5min of expiry.',
    ],
    docUrl: 'https://developers.facebook.com/tools/explorer/',
    docLabel: 'Graph API Explorer',
  },
  ai_router: {
    summary: 'Uses a constrained OpenAI or Anthropic decision to select one downstream workflow step.',
    tips: [
      'Configure reusable branch names and decision guidance on this processor.',
      'Use each branch + handle in the workflow canvas to connect its target step.',
      'A target step can trigger a sub-workflow using the normal step sub-workflow configuration.',
      'Use default_route to choose the branch taken when the model call fails.',
    ],
    docUrl: 'https://platform.openai.com/docs/guides/function-calling',
    docLabel: 'OpenAI Function Calling',
  },
};

type FieldErrors = Record<string, string>;
type AIRouteValue = { name: string; description: string };
type AIRouterProvider = 'openai' | 'anthropic';

const AI_ROUTER_DEFAULT_MODELS: Record<AIRouterProvider, string> = {
  openai: 'gpt-4.1-mini',
  anthropic: 'claude-haiku-4-5',
};

const AI_ROUTER_MODELS: Record<AIRouterProvider, Array<{ value: string; label: string }>> = {
  openai: [
    { value: 'gpt-4.1-mini', label: 'GPT-4.1 mini (recommended)' },
    { value: 'gpt-4.1-nano', label: 'GPT-4.1 nano (fastest)' },
    { value: 'gpt-4.1', label: 'GPT-4.1 (highest accuracy)' },
  ],
  anthropic: [
    { value: 'claude-haiku-4-5', label: 'Claude Haiku 4.5 (recommended)' },
    { value: 'claude-sonnet-4-20250514', label: 'Claude Sonnet 4' },
    { value: 'claude-opus-4-8', label: 'Claude Opus 4.8' },
  ],
};

const AI_ROUTER_FIELD_LABELS: Record<string, string> = {
  provider: 'AI provider',
  model: 'Routing model',
  instruction: 'Routing instruction',
  routes: 'Branches',
  default_route: 'Failure fallback',
  api_key: 'Provider API key',
};

const scalarConfigurationValue = (value: unknown): string | number => {
  if (typeof value === 'string' || typeof value === 'number') return value;
  if (value === undefined || value === null) return '';
  return String(value);
};

const structuredConfigurationValue = (value: unknown, type: 'array' | 'object'): string => {
  if (typeof value === 'string') return value;
  return JSON.stringify(value ?? (type === 'array' ? [] : {}), null, 2);
};

const aiRouteValues = (value: unknown): AIRouteValue[] => {
  let parsed = value;
  if (typeof value === 'string') {
    try {
      parsed = JSON.parse(value);
    } catch {
      return [];
    }
  }
  if (!Array.isArray(parsed)) return [];
  return parsed.map((route) => {
    const candidate = route && typeof route === 'object' && !Array.isArray(route)
      ? route as Record<string, unknown>
      : {};
    return {
      name: typeof candidate.name === 'string' ? candidate.name : '',
      description: typeof candidate.description === 'string' ? candidate.description : '',
    };
  });
};

const mergePresetSchemaRows = (preset: SchemaRow[], loadedRows: SchemaRow[]): SchemaRow[] => {
  const presetNames = new Set(preset.map((row) => row.name));
  return [
    ...preset.map((presetRow) => loadedRows.find((row) => row.name === presetRow.name) || { ...presetRow }),
    ...loadedRows.filter((row) => !presetNames.has(row.name)),
  ];
};

const hasSecretInput = (secret?: SecretValue): boolean => {
  if (!secret) return false;
  return !!(
    secret.text?.trim() ||
    secret.k8sSecretRef?.name?.trim() ||
    secret.k8sSecretRef?.key?.trim()
  );
};

const detectSecretSource = (secret?: SecretValue): SecretSource => {
  if (secret?.k8sSecretRef !== undefined) return 'k8sSecretRef';
  return 'text';
};

const validateSecretValue = (secret: SecretValue | undefined, required: boolean): string | null => {
  const hasInput = hasSecretInput(secret);
  if (!required && !hasInput) return null;
  if (required && !hasInput) return 'Secret value is required';

  const source = detectSecretSource(secret);
  if (source === 'text') {
    return secret?.text?.trim() ? null : 'Secret text is required';
  }
  if (!secret?.k8sSecretRef?.name?.trim()) return 'Kubernetes secret name is required';
  if (!secret?.k8sSecretRef?.key?.trim()) return 'Kubernetes secret key is required';
  return null;
};

const normalizeSecretValue = (secret?: SecretValue): SecretValue | undefined => {
  if (!secret || !hasSecretInput(secret)) return undefined;
  const source = detectSecretSource(secret);
  if (source === 'text') {
    return { text: secret.text?.trim() || '' };
  }
  return {
    k8sSecretRef: {
      name: secret.k8sSecretRef?.name?.trim() || '',
      key: secret.k8sSecretRef?.key?.trim() || '',
    },
  };
};

const getProcessorTypeFromData = (processor: Processor): ProcessorType => {
  if (processor.integration) {
    const name = processor.integration.integration;
    if (name === 'dropbox' || name === 'instagram_poster' || name === 'ai_router') {
      return name;
    }
    // Unknown integration name — fall through to http (for graceful display).
    return 'http';
  }
  if (processor.http) {
    // Detect lambda types by URL pattern
    const url = processor.http.lambdas?.[0]?.url || '';
    for (const [pattern, type] of Object.entries(LAMBDA_URL_PATTERNS)) {
      if (url.includes(pattern)) return type;
    }
    return 'http';
  }
  if (processor.delayed) return 'delayed';
  return 'http';
};

export const CreateProcessorPage = () => {
  const { processorId } = useParams<{ processorId: string }>();
  const isNew = !processorId || processorId === 'new';
  const navigate = useNavigate();
  const { createProcessor, updateProcessor, getProcessor, deleteProcessor, loading, error } = useProcessors();
  const { secrets, fetchSecrets } = useSecrets();

  const [id, setId] = useState('');
  const [domain, setDomain] = useState('');
  const [processorType, setProcessorType] = useState<ProcessorType>('http');

  // Type combobox state
  const [typeSearch, setTypeSearch] = useState('');
  const [typeDropdownOpen, setTypeDropdownOpen] = useState(false);
  const typeComboboxRef = useRef<HTMLDivElement>(null);
  const [helpExpanded, setHelpExpanded] = useState(true);

  // Track whether we've loaded existing processor data
  const [loaded, setLoaded] = useState(isNew);
  const [successMessage, setSuccessMessage] = useState<string | null>(null);

  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (typeComboboxRef.current && !typeComboboxRef.current.contains(e.target as Node)) {
        setTypeDropdownOpen(false);
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  useEffect(() => {
    fetchSecrets();
  }, [fetchSecrets]);

  const filteredTypeOptions = useMemo(() => {
    if (!typeSearch.trim()) return PROCESSOR_TYPE_OPTIONS;
    const q = typeSearch.toLowerCase();
    return PROCESSOR_TYPE_OPTIONS.filter(
      (opt) => opt.label.toLowerCase().includes(q) || opt.description.toLowerCase().includes(q)
    );
  }, [typeSearch]);

  const selectedTypeOption = PROCESSOR_TYPE_OPTIONS.find((opt) => opt.value === processorType);

  // HTTP config
  const [lambdas, setLambdas] = useState<Lambda[]>([{ url: '', weight: 100 }]);
  const [maxRetries, setMaxRetries] = useState(3);
  const [maxExecutionTimeMs, setMaxExecutionTimeMs] = useState(30000);

  // Delayed config
  const [durationMs, setDurationMs] = useState(0);
  const [integrationOperation, setIntegrationOperation] = useState('');

  // Schema + documentation
  const [inputSchemaRows, setInputSchemaRows] = useState<SchemaRow[]>([]);
  const [outputSchemaRows, setOutputSchemaRows] = useState<SchemaRow[]>([]);
  const [documentation, setDocumentation] = useState('');

  // Configuration
  const [configurationRows, setConfigurationRows] = useState<SchemaRow[]>([]);
  const [configurationValues, setConfigurationValues] = useState<Record<string, unknown>>({});
  const [secretConfigurationValues, setSecretConfigurationValues] = useState<Record<string, SecretValue>>({});
  const [secretEditorMode, setSecretEditorMode] = useState<Record<string, SecretEditorMode>>({});
  const [secretNameSearch, setSecretNameSearch] = useState<Record<string, string>>({});
  const [secretNameDropdownOpen, setSecretNameDropdownOpen] = useState<Record<string, boolean>>({});
  const [secretKeySearch, setSecretKeySearch] = useState<Record<string, string>>({});
  const [secretKeyDropdownOpen, setSecretKeyDropdownOpen] = useState<Record<string, boolean>>({});

  const aiRoutes = useMemo(() => aiRouteValues(configurationValues.routes), [configurationValues.routes]);
  const aiRouterProvider: AIRouterProvider = configurationValues.provider === 'anthropic' ? 'anthropic' : 'openai';
  const aiRouterModels = AI_ROUTER_MODELS[aiRouterProvider];

  const updateAIRoutes = useCallback((routes: AIRouteValue[]) => {
    setConfigurationValues((prev) => ({ ...prev, routes }));
    setFieldErrors((prev) => ({ ...prev, 'config.routes': '' }));
  }, []);

  const updateAIRoute = useCallback((index: number, field: keyof AIRouteValue, value: string) => {
    updateAIRoutes(aiRoutes.map((route, routeIndex) => (
      routeIndex === index ? { ...route, [field]: value } : route
    )));
  }, [aiRoutes, updateAIRoutes]);

  const updateAIRouterProvider = useCallback((provider: AIRouterProvider) => {
    setConfigurationValues((prev) => ({
      ...prev,
      provider,
      model: AI_ROUTER_DEFAULT_MODELS[provider],
    }));
    setSecretConfigurationValues((prev) => {
      const next = { ...prev };
      delete next.api_key;
      return next;
    });
    setSecretEditorMode((prev) => {
      const next = { ...prev };
      delete next.api_key;
      return next;
    });
    setFieldErrors((prev) => ({
      ...prev,
      'config.provider': '',
      'config.model': '',
      'secret.api_key': '',
    }));
  }, []);

  const [formError, setFormError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [saving, setSaving] = useState(false);

  // Load existing processor in edit mode
  useEffect(() => {
    if (isNew) return;
    let cancelled = false;
    (async () => {
      try {
        const result = await getProcessor(processorId!);
        const processor = result as Processor;
        if (cancelled || !processor) return;
        setId(processor.id);
        const type = getProcessorTypeFromData(processor);
        const defaults = LAMBDA_DEFAULTS[type];
        setProcessorType(type);
        setDomain(processor.domain || '');
        if (processor.http) {
          setLambdas(processor.http.lambdas?.length ? processor.http.lambdas : [{ url: '', weight: 100 }]);
          setMaxRetries(processor.http.maxRetries || 0);
          setMaxExecutionTimeMs(processor.http.maxExecutionTimeMs || 0);
        }
        if (processor.integration) {
          setIntegrationOperation(processor.integration.operation);
          setMaxRetries(processor.integration.maxRetries || 0);
          setMaxExecutionTimeMs(processor.integration.maxExecutionTimeMs || 0);
        }
        if (processor.delayed) {
          setDurationMs(processor.delayed.durationMs || 0);
        }
        const loadedInputRows = processor.inputSchema
          ? schemaToRows(processor.inputSchema)
          : defaults?.inputSchema.map((row) => ({ ...row })) || [];
        const loadedOutputRows = processor.outputSchema
          ? schemaToRows(processor.outputSchema)
          : defaults?.outputSchema.map((row) => ({ ...row })) || [];
        setInputSchemaRows(type === 'ai_router' && defaults
          ? mergePresetSchemaRows(defaults.inputSchema, loadedInputRows)
          : loadedInputRows);
        setOutputSchemaRows(type === 'ai_router' && defaults
          ? mergePresetSchemaRows(defaults.outputSchema, loadedOutputRows)
          : loadedOutputRows);
        setDocumentation(processor.documentation || defaults?.documentation || '');
        const loadedConfigurationRows = processor.configuration
          ? schemaToRows(processor.configuration)
          : defaults?.configuration.map((row) => ({ ...row })) || [];
        const rows = (type === 'ai_router' && defaults
          ? mergePresetSchemaRows(defaults.configuration, loadedConfigurationRows)
          : loadedConfigurationRows
        );
        setConfigurationRows(rows);

        const publicConfigValues: Record<string, unknown> = {
          ...(defaults?.defaultConfigurationValues || {}),
          ...(processor.configurationValues || {}),
        };
        if (type === 'ai_router' && processor.configurationValues?.provider === undefined) {
          // Provider-less processors predate OpenAI support and were Anthropic-only.
          publicConfigValues.provider = 'anthropic';
          if (processor.configurationValues?.model === undefined) {
            publicConfigValues.model = AI_ROUTER_DEFAULT_MODELS.anthropic;
          }
        }
        const loadedSecretValues: Record<string, SecretValue> = { ...(processor.secretConfigurationValues || {}) };

        for (const row of rows) {
          const fieldName = row.name.trim();
          if (!fieldName || row.type !== 'secret') continue;

          if (!loadedSecretValues[fieldName] && publicConfigValues[fieldName] !== undefined) {
            loadedSecretValues[fieldName] = { text: String(publicConfigValues[fieldName]) };
          }
          delete publicConfigValues[fieldName];
        }

        const initialSecretModes: Record<string, SecretEditorMode> = {};
        for (const [fieldName, secretValue] of Object.entries(loadedSecretValues)) {
          if (detectSecretSource(secretValue) !== 'k8sSecretRef' && hasSecretInput(secretValue)) {
            initialSecretModes[fieldName] = 'advanced';
          }
        }

        setConfigurationValues(publicConfigValues);
        setSecretConfigurationValues(loadedSecretValues);
        setSecretEditorMode(initialSecretModes);
        setLoaded(true);
      } catch {
        setFormError('Failed to load processor');
        setLoaded(true);
      }
    })();
    return () => { cancelled = true; };
  }, [isNew, processorId]); // eslint-disable-line react-hooks/exhaustive-deps

  const addLambda = useCallback(() => {
    setLambdas((prev) => [...prev, { url: '', weight: 100 }]);
  }, []);

  const removeLambda = useCallback((index: number) => {
    setLambdas((prev) => prev.filter((_, i) => i !== index));
  }, []);

  const updateLambda = useCallback((index: number, field: keyof Lambda, value: string | number) => {
    setLambdas((prev) =>
      prev.map((lambda, i) => (i === index ? { ...lambda, [field]: value } : lambda))
    );
  }, []);

  const validate = useCallback((): FieldErrors => {
    const errors: FieldErrors = {};

    if (!id.trim()) {
      errors.id = 'ID is required';
    }

    if (processorType === 'http') {
      const hasEmptyUrl = lambdas.some((l) => !l.url.trim());
      if (lambdas.length === 0 || hasEmptyUrl) {
        errors.lambdas = 'At least one lambda with a URL is required';
      }
    }

    if (processorType === 'delayed') {
      if (durationMs <= 0) {
        errors.durationMs = 'Duration must be greater than 0';
      }
    }

    // Validate schema rows: no empty names, no duplicates
    const validateSchemaRows = (rows: typeof inputSchemaRows, prefix: string) => {
      const names = new Set<string>();
      for (const row of rows) {
        const name = row.name.trim();
        if (!name) {
          errors[prefix] = 'Field names cannot be empty';
          break;
        }
        if (names.has(name)) {
          errors[prefix] = `Duplicate field name: "${name}"`;
          break;
        }
        names.add(name);
      }
    };
    validateSchemaRows(inputSchemaRows, 'inputSchema');
    validateSchemaRows(outputSchemaRows, 'outputSchema');
    validateSchemaRows(configurationRows, 'configuration');

    for (const row of configurationRows) {
      const fieldName = row.name.trim();
      if (!fieldName) continue;
      if (row.type === 'secret') {
        const err = validateSecretValue(secretConfigurationValues[fieldName], row.required);
        if (err) errors[`secret.${fieldName}`] = err;
        continue;
      }

      const value = configurationValues[fieldName];
      if (row.required && (value === undefined || value === null || value === '')) {
        errors[`config.${fieldName}`] = 'Value is required';
        continue;
      }
      if ((row.type === 'array' || row.type === 'object') && value !== undefined && value !== '') {
        try {
          const parsed = typeof value === 'string' ? JSON.parse(value) : value;
          if (row.type === 'array' && !Array.isArray(parsed)) {
            errors[`config.${fieldName}`] = 'Value must be a JSON array';
          }
          if (row.type === 'object' && (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed))) {
            errors[`config.${fieldName}`] = 'Value must be a JSON object';
          }
        } catch {
          errors[`config.${fieldName}`] = `Value must be valid JSON ${row.type}`;
        }
      }
    }

    if (processorType === 'ai_router') {
      if (configurationValues.provider !== 'openai' && configurationValues.provider !== 'anthropic') {
        errors['config.provider'] = 'Select OpenAI or Anthropic';
      }
      const routeNames = new Set<string>();
      if (aiRoutes.length === 0) {
        errors['config.routes'] = 'Add at least one branch';
      }
      for (const route of aiRoutes) {
        const name = route.name.trim().toLowerCase();
        if (!name) {
          errors['config.routes'] = 'Every branch requires a name';
          break;
        }
        if (!route.description.trim()) {
          errors['config.routes'] = `Describe when branch "${route.name.trim()}" should be selected`;
          break;
        }
        if (routeNames.has(name)) {
          errors['config.routes'] = `Duplicate branch name: "${route.name.trim()}"`;
          break;
        }
        routeNames.add(name);
      }
      if (!errors['config.routes'] && !routeNames.has('continue')) {
        errors['config.routes'] = 'Add a continue branch for the default path';
      }
      const defaultRoute = typeof configurationValues.default_route === 'string'
        ? configurationValues.default_route.trim().toLowerCase()
        : 'continue';
      if (!errors['config.routes'] && defaultRoute && !routeNames.has(defaultRoute)) {
        errors['config.default_route'] = 'Failure fallback must match a configured branch';
      }
    }

    return errors;
  }, [id, processorType, lambdas, durationMs, inputSchemaRows, outputSchemaRows, configurationRows, configurationValues, secretConfigurationValues, aiRoutes]);

  const handleSave = useCallback(async () => {
    setFormError(null);
    setSuccessMessage(null);

    const errors = validate();
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) {
      return;
    }

    const processor: Processor = { id: id.trim() };
    // Empty means the default domain; the backend normalizes it either way.
    if (domain.trim()) processor.domain = domain.trim();

    if (isIntegrationType(processorType)) {
      const def = getIntegration(processorType);
      if (!def) {
        setFormError(`Unknown integration type: ${processorType}`);
        return;
      }
      processor.integration = {
        integration: def.name,
        operation: integrationOperation || def.defaultOperation,
        maxRetries,
        maxExecutionTimeMs,
      };
    } else if (processorType === 'http' || isLambdaType(processorType)) {
      const effectiveLambdas = isLambdaType(processorType) && LAMBDA_INTERNAL_URLS[processorType]
        ? [{ url: LAMBDA_INTERNAL_URLS[processorType], weight: 100 }]
        : lambdas.map((l) => ({ url: l.url.trim(), weight: l.weight || 100 }));
      processor.http = {
        lambdas: effectiveLambdas,
        maxRetries,
        maxExecutionTimeMs,
      };
    } else if (processorType === 'delayed') {
      processor.delayed = { durationMs };
    }

    const inputSchema = rowsToSchema(inputSchemaRows);
    const outputSchema = rowsToSchema(outputSchemaRows);
    if (Object.keys(inputSchema).length > 0) processor.inputSchema = inputSchema;
    if (Object.keys(outputSchema).length > 0) processor.outputSchema = outputSchema;
    if (documentation.trim()) processor.documentation = documentation.trim();

    const configuration = rowsToSchema(configurationRows);
    if (Object.keys(configuration).length > 0) processor.configuration = configuration;

    const secretFieldNames = new Set(
      configurationRows
        .filter((row) => row.type === 'secret' && row.name.trim())
        .map((row) => row.name.trim()),
    );

    const filteredConfigValues: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(configurationValues)) {
      if (!secretFieldNames.has(key)) {
        const row = configurationRows.find((candidate) => candidate.name.trim() === key);
        filteredConfigValues[key] = row && (row.type === 'array' || row.type === 'object') && typeof value === 'string'
          ? JSON.parse(value)
          : value;
      }
    }
    if (Object.keys(filteredConfigValues).length > 0) {
      processor.configurationValues = filteredConfigValues;
    }

    const filteredSecretValues: Record<string, SecretValue> = {};
    for (const [key, secret] of Object.entries(secretConfigurationValues)) {
      if (!secretFieldNames.has(key)) continue;
      const normalized = normalizeSecretValue(secret);
      if (normalized) {
        filteredSecretValues[key] = normalized;
      }
    }
    if (Object.keys(filteredSecretValues).length > 0) {
      processor.secretConfigurationValues = filteredSecretValues;
    }

    setSaving(true);
    try {
      if (isNew) {
        await createProcessor(processor);
        navigate(`/app/processors/${processor.id}`);
      } else {
        await updateProcessor(processor);
        setSuccessMessage('Processor updated successfully');
      }
    } catch (err: unknown) {
      setFormError(err instanceof Error ? err.message : (isNew ? 'Failed to create processor' : 'Failed to update processor'));
    } finally {
      setSaving(false);
    }
  }, [id, domain, processorType, integrationOperation, lambdas, maxRetries, maxExecutionTimeMs, durationMs, inputSchemaRows, outputSchemaRows, documentation, configurationRows, configurationValues, secretConfigurationValues, isNew, createProcessor, updateProcessor, navigate, validate]);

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

  const renderSecretConfigurationInput = (row: SchemaRow) => {
    const fieldName = row.name.trim();
    const secretValue = secretConfigurationValues[fieldName];
    const source = detectSecretSource(secretValue);
    const mode: SecretEditorMode = secretEditorMode[fieldName] ?? (
      source === 'k8sSecretRef' || !hasSecretInput(secretValue) ? 'secretRef' : 'advanced'
    );
    const selectedSecretName = secretValue?.k8sSecretRef?.name ?? '';
    const selectedSecret = secrets.find((s) => s.name === selectedSecretName);
    const availableKeys = selectedSecret?.keys ?? [];
    const secretQuery = secretNameSearch[fieldName] ?? '';
    const keyQuery = secretKeySearch[fieldName] ?? '';
    const filteredSecrets = !secretQuery.trim()
      ? secrets
      : secrets.filter((s) => `${s.name} ${s.keys.join(' ')}`.toLowerCase().includes(secretQuery.toLowerCase()));
    const filteredKeys = !keyQuery.trim()
      ? availableKeys
      : availableKeys.filter((key) => key.toLowerCase().includes(keyQuery.toLowerCase()));

    const clearSecretError = () => {
      setFieldErrors((prev) => ({ ...prev, [`secret.${fieldName}`]: '' }));
    };

    const setSecretFieldValue = (value: SecretValue) => {
      setSecretConfigurationValues((prev) => ({ ...prev, [fieldName]: value }));
      clearSecretError();
    };

    const switchToSecretPicker = () => {
      setSecretEditorMode((prev) => ({ ...prev, [fieldName]: 'secretRef' }));
      setSecretFieldValue({
        k8sSecretRef: {
          name: secretValue?.k8sSecretRef?.name || '',
          key: secretValue?.k8sSecretRef?.key || '',
        },
      });
    };

    return (
      <div className="space-y-2">
        {mode === 'secretRef' ? (
          <>
            {secrets.length === 0 ? (
              <p className="text-[10px] text-slate-400">No managed secrets found. Switch to advanced mode for manual input.</p>
            ) : (
              <div className="space-y-2">
                <div className="relative">
                  {selectedSecretName && !secretNameDropdownOpen[fieldName] ? (
                    <button
                      type="button"
                      onClick={() => {
                        setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldName]: true }));
                        setSecretNameSearch((prev) => ({ ...prev, [fieldName]: '' }));
                      }}
                      className="w-full flex items-center justify-between px-3 py-2 text-xs border border-slate-300 rounded-lg hover:bg-slate-50"
                    >
                      <div className="truncate text-left">
                        <span className="text-slate-900">{selectedSecretName}</span>
                        <span className="text-slate-400 ml-1.5">— {selectedSecret?.keys.length ?? 0} key{(selectedSecret?.keys.length ?? 0) !== 1 ? 's' : ''}</span>
                      </div>
                      <ChevronDown size={12} className="ml-2 text-slate-400 flex-shrink-0" />
                    </button>
                  ) : (
                    <div className="relative">
                      <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                      <input
                        type="text"
                        value={secretQuery}
                        onChange={(e) => {
                          setSecretNameSearch((prev) => ({ ...prev, [fieldName]: e.target.value }));
                          setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldName]: true }));
                        }}
                        onFocus={() => setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldName]: true }))}
                        onBlur={() => setTimeout(() => {
                          setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldName]: false }));
                        }, 120)}
                        placeholder="Search secrets..."
                        autoComplete="off"
                        className="w-full pl-8 pr-8 px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                      />
                      <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
                    </div>
                  )}
                  {secretNameDropdownOpen[fieldName] && (
                    <div className="absolute z-10 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                      {filteredSecrets.length > 0 ? (
                        filteredSecrets.map((secret) => (
                          <button
                            key={secret.name}
                            type="button"
                            onMouseDown={(e) => e.preventDefault()}
                            onClick={() => {
                              const nextKey = secret.keys.length === 1 ? secret.keys[0] : '';
                              setSecretFieldValue({ k8sSecretRef: { name: secret.name, key: nextKey } });
                              setSecretNameSearch((prev) => ({ ...prev, [fieldName]: '' }));
                              setSecretKeySearch((prev) => ({ ...prev, [fieldName]: '' }));
                              setSecretNameDropdownOpen((prev) => ({ ...prev, [fieldName]: false }));
                            }}
                            className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${secret.name === selectedSecretName ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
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

                {selectedSecretName ? (
                  availableKeys.length > 0 ? (
                    <div className="relative">
                      {secretValue?.k8sSecretRef?.key && !secretKeyDropdownOpen[fieldName] ? (
                        <button
                          type="button"
                          onClick={() => {
                            setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldName]: true }));
                            setSecretKeySearch((prev) => ({ ...prev, [fieldName]: '' }));
                          }}
                          className="w-full flex items-center justify-between px-3 py-2 text-xs border border-slate-300 rounded-lg hover:bg-slate-50"
                        >
                          <span className="truncate text-left text-slate-900">{secretValue.k8sSecretRef?.key}</span>
                          <ChevronDown size={12} className="ml-2 text-slate-400 flex-shrink-0" />
                        </button>
                      ) : (
                        <div className="relative">
                          <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                          <input
                            type="text"
                            value={keyQuery}
                            onChange={(e) => {
                              setSecretKeySearch((prev) => ({ ...prev, [fieldName]: e.target.value }));
                              setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldName]: true }));
                            }}
                            onFocus={() => setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldName]: true }))}
                            onBlur={() => setTimeout(() => {
                              setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldName]: false }));
                            }, 120)}
                            placeholder="Search secret keys..."
                            autoComplete="off"
                            className="w-full pl-8 pr-8 px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                          />
                          <ChevronDown size={12} className="absolute right-3 top-1/2 -translate-y-1/2 text-slate-400" />
                        </div>
                      )}
                      {secretKeyDropdownOpen[fieldName] && (
                        <div className="absolute z-10 mt-1 w-full bg-white border border-slate-200 rounded-lg shadow-lg max-h-48 overflow-y-auto">
                          {filteredKeys.length > 0 ? (
                            filteredKeys.map((key) => (
                              <button
                                key={key}
                                type="button"
                                onMouseDown={(e) => e.preventDefault()}
                                onClick={() => {
                                  setSecretFieldValue({
                                    k8sSecretRef: {
                                      name: selectedSecretName,
                                      key,
                                    },
                                  });
                                  setSecretKeySearch((prev) => ({ ...prev, [fieldName]: '' }));
                                  setSecretKeyDropdownOpen((prev) => ({ ...prev, [fieldName]: false }));
                                }}
                                className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${key === secretValue?.k8sSecretRef?.key ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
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
                      value={secretValue?.k8sSecretRef?.key ?? ''}
                      onChange={(e) => {
                        const value = e.target.value;
                        setSecretFieldValue({
                          k8sSecretRef: {
                            name: selectedSecretName,
                            key: value,
                          },
                        });
                      }}
                      placeholder="Secret key"
                      className="w-full px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                    />
                  )
                ) : null}
              </div>
            )}
            <button
              type="button"
              onClick={() => setSecretEditorMode((prev) => ({ ...prev, [fieldName]: 'advanced' }))}
              className="text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
            >
              Use advanced secret input
            </button>
          </>
        ) : (
          <>
            <select
              value={source}
              onChange={(e) => {
                const nextSource = e.target.value as SecretSource;
                if (nextSource === 'text') {
                  setSecretFieldValue({ text: secretValue?.text || '' });
                  return;
                }
                setSecretFieldValue({
                  k8sSecretRef: {
                    name: secretValue?.k8sSecretRef?.name || '',
                    key: secretValue?.k8sSecretRef?.key || '',
                  },
                });
              }}
              className="w-full px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
            >
              <option value="text">Inline Text</option>
              <option value="k8sSecretRef">Managed Secret Reference</option>
            </select>

            {source === 'text' && (
              <input
                type="password"
                value={secretValue?.text ?? ''}
                onChange={(e) => setSecretFieldValue({ text: e.target.value })}
                placeholder={row.description || row.name}
                className="w-full px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
              />
            )}

            {source === 'k8sSecretRef' && (
              <div className="space-y-2">
                <input
                  type="text"
                  value={secretValue?.k8sSecretRef?.name ?? ''}
                  onChange={(e) => {
                    const value = e.target.value;
                    setSecretFieldValue({
                      k8sSecretRef: {
                        name: value,
                        key: secretValue?.k8sSecretRef?.key || '',
                      },
                    });
                  }}
                  placeholder="Secret name"
                  className="w-full px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                />
                <input
                  type="text"
                  value={secretValue?.k8sSecretRef?.key ?? ''}
                  onChange={(e) => {
                    const value = e.target.value;
                    setSecretFieldValue({
                      k8sSecretRef: {
                        name: secretValue?.k8sSecretRef?.name || '',
                        key: value,
                      },
                    });
                  }}
                  placeholder="Secret key"
                  className="w-full px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                />
              </div>
            )}

            <button
              type="button"
              onClick={switchToSecretPicker}
              className="text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
            >
              Use secret picker
            </button>
          </>
        )}
        {fieldErrors[`secret.${fieldName}`] ? (
          <p className="text-[10px] text-red-500">{fieldErrors[`secret.${fieldName}`]}</p>
        ) : null}
      </div>
    );
  };

  if (!loaded) {
    return (
      <div className="space-y-6">
        <button onClick={() => navigate(PATHS.PROCESSORS)} className="flex items-center space-x-2 text-sm text-slate-600 hover:text-slate-900">
          <ArrowLeft size={16} />
          <span>Back to Processors</span>
        </button>
        <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-12 text-center">
          <p className="text-sm text-slate-500">Loading processor...</p>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Back link */}
      <Button variant="ghost" icon={ArrowLeft} onClick={() => navigate(PATHS.PROCESSORS)}>Back to Processors</Button>

      {/* Header */}
      <div className="flex justify-between items-start">
        <div>
          <h1 className="text-xl font-bold text-slate-900">{isNew ? 'New Processor' : 'Edit Processor'}</h1>
          <p className="mt-1 text-xs text-slate-500">{isNew ? 'Create a new workflow step processor' : `Editing processor: ${processorId}`}</p>
        </div>
        <div className="flex items-center space-x-2">
          {!isNew && (
            <Button variant="danger" icon={Trash2} onClick={handleDelete} className="px-3">Delete</Button>
          )}
          <Button icon={Save} onClick={handleSave} loading={saving} loadingText={isNew ? 'Creating...' : 'Saving...'} disabled={loading}>
            {isNew ? 'Create Processor' : 'Save Changes'}
          </Button>
        </div>
      </div>

      {/* Success message */}
      {successMessage && (
        <div className="bg-green-50 border border-green-200 rounded-lg p-3">
          <p className="text-xs text-green-800 font-medium">{successMessage}</p>
        </div>
      )}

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
                <label className={labelClass}>Processor ID{requiredStar}</label>
                <input
                  type="text"
                  value={id}
                  onChange={(e) => { setId(e.target.value); setFieldErrors((p) => ({ ...p, id: '' })); }}
                  placeholder="my-http-processor"
                  className={`${inputClass('id')}${!isNew ? ' bg-slate-100 text-slate-500 cursor-not-allowed' : ''}`}
                  readOnly={!isNew}
                />
                {fieldErrorMsg('id')}
              </div>
              <div>
                <label className={labelClass}>Domain</label>
                <DomainSelect value={domain} onChange={setDomain} className={inputClass()} />
              </div>
              <div>
                <label className={labelClass}>Type{requiredStar}</label>
                {!isNew ? (
                  <div className={`${inputClass()} bg-slate-100 text-slate-500 cursor-not-allowed`}>
                    <span>{selectedTypeOption?.label}</span>
                    <span className="text-slate-400 ml-1.5">— {selectedTypeOption?.description}</span>
                  </div>
                ) : (
                <div ref={typeComboboxRef} className="relative">
                  {processorType && !typeDropdownOpen ? (
                    <div className={`flex items-center justify-between ${inputClass()} cursor-pointer`} onClick={() => setTypeDropdownOpen(true)}>
                      <div className="truncate">
                        <span className="text-slate-900">{selectedTypeOption?.label}</span>
                        <span className="text-slate-400 ml-1.5">— {selectedTypeOption?.description}</span>
                      </div>
                      <ChevronDown size={12} className="ml-2 text-slate-400 flex-shrink-0" />
                    </div>
                  ) : (
                    <div className="relative">
                      <Search size={12} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                      <input
                        type="text"
                        value={typeSearch}
                        onChange={(e) => { setTypeSearch(e.target.value); setTypeDropdownOpen(true); }}
                        onFocus={() => setTypeDropdownOpen(true)}
                        placeholder="Search processor types..."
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
                              setProcessorType(opt.value);
                              setTypeSearch('');
                              setTypeDropdownOpen(false);
                              setFieldErrors({});
                              // Auto-fill schemas and config for lambda types
                              const defaults = LAMBDA_DEFAULTS[opt.value];
                              if (defaults) {
                                const integrationDef = isIntegrationType(opt.value) ? getIntegration(opt.value) : undefined;
                                setInputSchemaRows(defaults.inputSchema.map((row) => ({ ...row })));
                                setOutputSchemaRows(defaults.outputSchema.map((row) => ({ ...row })));
                                setConfigurationRows(defaults.configuration.map((row) => ({ ...row })));
                                setDocumentation(defaults.documentation);
                                setLambdas([{ url: LAMBDA_INTERNAL_URLS[opt.value] || defaults.urlSuffix, weight: 100 }]);
                                setMaxRetries(3);
                                setMaxExecutionTimeMs(defaults.defaultMaxExecutionTimeMs);
                                setIntegrationOperation(integrationDef?.defaultOperation || '');
                                setConfigurationValues({ ...defaults.defaultConfigurationValues });
                                setSecretConfigurationValues({});
                                setSecretEditorMode({});
                                setSecretNameSearch({});
                                setSecretNameDropdownOpen({});
                                setSecretKeySearch({});
                                setSecretKeyDropdownOpen({});
                              }
                            }}
                            className={`w-full text-left px-3 py-2 hover:bg-[var(--wf-primary-soft-bg)] transition-colors ${opt.value === processorType ? 'bg-[var(--wf-primary-soft-bg)]' : ''}`}
                          >
                            <div className="text-xs font-medium text-slate-900">{opt.label}</div>
                            <div className="text-[10px] text-slate-400">{opt.description}</div>
                          </button>
                        ))
                      ) : (
                        <div className="px-3 py-4 text-center">
                          <p className="text-[10px] text-slate-400">No matching types</p>
                        </div>
                      )}
                    </div>
                  )}
                </div>
                )}
              </div>
            </div>
          </div>
        </div>

        {/* Right column: Type-specific config */}
        <div className="space-y-6">
          <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
            <h2 className="text-sm font-semibold text-slate-900 mb-4">
              {selectedTypeOption?.label} Configuration
            </h2>

            {/* Processor help card */}
            {PROCESSOR_TYPE_HELP[processorType] && (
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
                    <p className="text-[11px] text-slate-600">{PROCESSOR_TYPE_HELP[processorType].summary}</p>
                    <ul className="space-y-1 pl-4 list-disc">
                      {PROCESSOR_TYPE_HELP[processorType].tips.map((tip, i) => (
                        <li key={i} className="text-[10px] text-slate-500">{tip}</li>
                      ))}
                    </ul>
                    {PROCESSOR_TYPE_HELP[processorType].docUrl && (
                      <a
                        href={PROCESSOR_TYPE_HELP[processorType].docUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-1 text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
                      >
                        {PROCESSOR_TYPE_HELP[processorType].docLabel}
                        <ExternalLink size={10} />
                      </a>
                    )}
                  </div>
                )}
              </div>
            )}

            <div className="space-y-4">
              {(isLambdaType(processorType) || isIntegrationType(processorType)) && (
                <>
                  <div>
                    <label className={labelClass}>Max Retries</label>
                    <input type="number" value={maxRetries} onChange={(e) => setMaxRetries(parseInt(e.target.value) || 0)} min={0} className={inputClass()} />
                  </div>
                  <div>
                    <label className={labelClass}>Max Execution Time (ms)</label>
                    <input type="number" value={maxExecutionTimeMs} onChange={(e) => setMaxExecutionTimeMs(parseInt(e.target.value) || 0)} min={0} className={inputClass()} />
                  </div>
                </>
              )}
              {isIntegrationType(processorType) && (() => {
                const def = getIntegration(processorType);
                if (!def) return null;
                const providerHelp = processorType === 'ai_router'
                  ? aiRouterProvider === 'openai'
                    ? { name: 'OpenAI', url: 'https://platform.openai.com/api-keys', label: 'OpenAI API Keys' }
                    : { name: 'Anthropic', url: 'https://console.anthropic.com/settings/keys', label: 'Anthropic Console' }
                  : { name: def.name, url: def.tokenHelpUrl, label: def.tokenHelpLabel };
                return (
                  <div className="space-y-3">
                    {def.operations.length > 1 && (
                      <div>
                        <label className={labelClass}>Operation</label>
                        <select
                          value={integrationOperation || def.defaultOperation}
                          onChange={(e) => setIntegrationOperation(e.target.value)}
                          className={inputClass()}
                        >
                          {def.operations.map((operation) => (
                            <option key={operation} value={operation}>{operation}</option>
                          ))}
                        </select>
                      </div>
                    )}
                    <div className="bg-blue-50 border border-blue-200 rounded-lg p-3">
                      <div className="flex items-start justify-between gap-2 mb-1">
                        <div className="text-xs font-medium text-blue-900">Integration: {def.displayName}</div>
                        <a
                          href={providerHelp.url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="shrink-0 inline-flex items-center gap-1 text-[10px] font-medium text-blue-700 hover:text-blue-900 underline"
                        >
                          <ExternalLink size={10} />
                          {providerHelp.label}
                        </a>
                      </div>
                      <div className="text-[10px] text-blue-800">
                        Provider: <code className="px-1 py-0.5 bg-blue-100 rounded">{providerHelp.name}</code>.
                        Refresh strategy: <code className="px-1 py-0.5 bg-blue-100 rounded">{def.refreshStrategy}</code>.
                      </div>
                    </div>
                  </div>
                );
              })()}
              {processorType === 'http' && (
                <>
                  <div>
                    <div className="flex items-center justify-between mb-2">
                      <label className={labelClass}>Lambdas{requiredStar}</label>
                      <button
                        type="button"
                        onClick={addLambda}
                        className="flex items-center space-x-1 text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
                      >
                        <Plus size={12} />
                        <span>Add Lambda</span>
                      </button>
                    </div>
                    {lambdas.map((lambda, index) => (
                      <div key={index} className="flex items-center space-x-2 mb-2">
                        <input
                          type="text"
                          value={lambda.url}
                          onChange={(e) => { updateLambda(index, 'url', e.target.value); setFieldErrors((p) => ({ ...p, lambdas: '' })); }}
                          placeholder="https://example.com/handler"
                          className="flex-1 px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                        />
                        <input
                          type="number"
                          value={lambda.weight}
                          onChange={(e) => updateLambda(index, 'weight', parseInt(e.target.value) || 0)}
                          placeholder="Weight"
                          className="w-20 px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none"
                        />
                        {lambdas.length > 1 && (
                          <button
                            type="button"
                            onClick={() => removeLambda(index)}
                            className="p-1 text-slate-400 hover:text-red-600 rounded transition-colors"
                          >
                            <X size={14} />
                          </button>
                        )}
                      </div>
                    ))}
                    {fieldErrorMsg('lambdas')}
                    <p className="text-[10px] text-slate-400">URL and weight for each lambda endpoint</p>
                  </div>
                  <div>
                    <label className={labelClass}>Max Retries</label>
                    <input type="number" value={maxRetries} onChange={(e) => setMaxRetries(parseInt(e.target.value) || 0)} min={0} className={inputClass()} />
                  </div>
                  <div>
                    <label className={labelClass}>Max Execution Time (ms)</label>
                    <input type="number" value={maxExecutionTimeMs} onChange={(e) => setMaxExecutionTimeMs(parseInt(e.target.value) || 0)} min={0} className={inputClass()} />
                  </div>
                </>
              )}
              {processorType === 'delayed' && (
                <div>
                  <label className={labelClass}>Duration (ms){requiredStar}</label>
                  <input type="number" value={durationMs} onChange={(e) => { setDurationMs(parseInt(e.target.value) || 0); setFieldErrors((p) => ({ ...p, durationMs: '' })); }} min={1} placeholder="5000" className={inputClass('durationMs')} />
                  {fieldErrorMsg('durationMs')}
                </div>
              )}
            </div>
          </div>
        </div>
      </div>

      {/* Schema + Documentation (full width) */}
      {(isNew || processorType === 'http' || isLambdaType(processorType) || isIntegrationType(processorType)) && (
        <>
          {/* Configuration schema + values */}
          <div className="grid grid-cols-2 gap-6">
            <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
              <SchemaEditor
                label="Configuration Schema"
                rows={configurationRows}
                onChange={setConfigurationRows}
                error={fieldErrors.configuration}
                readOnly={isLambdaType(processorType) || isIntegrationType(processorType)}
              />
            </div>
            <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
              <h2 className="text-sm font-semibold text-slate-900 mb-4">Configuration Values</h2>
              {configurationRows.length === 0 ? (
                <p className="text-[10px] text-slate-400 italic">Define configuration schema fields to enter values</p>
              ) : (
                <div className="space-y-3">
                  {configurationRows.filter(r => r.name.trim()).map((row) => (
                    <div key={row.name} className="space-y-1">
                      <label className="block text-[10px] font-medium text-slate-600">
                        {processorType === 'ai_router' ? AI_ROUTER_FIELD_LABELS[row.name] || row.name : row.name}
                        {row.required && <span className="text-red-500 ml-0.5">*</span>}
                        <span className="text-slate-400 ml-1">({row.type})</span>
                      </label>
                      {processorType === 'ai_router' && row.name === 'provider' ? (
                        <>
                          <div className="grid grid-cols-2 gap-2" role="group" aria-label="AI provider">
                            {(['openai', 'anthropic'] as AIRouterProvider[]).map((provider) => {
                              const selected = aiRouterProvider === provider;
                              return (
                                <button
                                  key={provider}
                                  type="button"
                                  aria-pressed={selected}
                                  onClick={() => {
                                    if (!selected) updateAIRouterProvider(provider);
                                  }}
                                  className={`px-3 py-2 text-left border rounded-lg transition-colors ${selected
                                    ? 'border-[var(--wf-accent)] bg-[var(--wf-primary-soft-bg)] text-slate-900'
                                    : 'border-slate-300 bg-white text-slate-600 hover:bg-slate-50'}`}
                                >
                                  <span className="block text-xs font-medium">{provider === 'openai' ? 'OpenAI' : 'Anthropic'}</span>
                                  <span className="block mt-0.5 text-[10px] text-slate-400">
                                    {provider === 'openai' ? 'GPT models' : 'Claude models'}
                                  </span>
                                </button>
                              );
                            })}
                          </div>
                          {fieldErrorMsg('config.provider')}
                        </>
                      ) : row.type === 'boolean' ? (
                        <label className="flex items-center gap-2 text-xs text-slate-600">
                          <input
                            type="checkbox"
                            checked={!!configurationValues[row.name]}
                            onChange={(e) => setConfigurationValues(prev => ({ ...prev, [row.name]: e.target.checked }))}
                            className="rounded border-slate-300 text-[var(--wf-accent)] focus:ring-[var(--wf-accent)]"
                          />
                          <span>{configurationValues[row.name] ? 'true' : 'false'}</span>
                        </label>
                      ) : row.type === 'secret' ? (
                        renderSecretConfigurationInput(processorType === 'ai_router' && row.name === 'api_key'
                          ? {
                              ...row,
                              description: aiRouterProvider === 'openai'
                                ? 'OpenAI API key (sk-...)'
                                : 'Anthropic API key (sk-ant-...)',
                            }
                          : row)
                      ) : row.type === 'text' ? (
                        <textarea
                          value={scalarConfigurationValue(configurationValues[row.name])}
                          onChange={(e) => setConfigurationValues(prev => ({ ...prev, [row.name]: e.target.value }))}
                          placeholder={row.description || row.name}
                          rows={3}
                          className="w-full px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none resize-y"
                        />
                      ) : processorType === 'ai_router' && row.name === 'routes' ? (
                        <div className="space-y-2">
                          {aiRoutes.map((route, index) => (
                            <div key={index} className="space-y-2 rounded-lg border border-slate-200 p-3">
                              <div className="flex items-center gap-2">
                                <input
                                  type="text"
                                  value={route.name}
                                  onChange={(event) => updateAIRoute(index, 'name', event.target.value)}
                                  placeholder="Branch name"
                                  className="min-w-0 flex-1 rounded-lg border border-slate-300 px-2 py-1.5 text-xs focus:ring-2 focus:ring-[var(--wf-accent)] outline-none"
                                />
                                <button
                                  type="button"
                                  onClick={() => updateAIRoutes(aiRoutes.filter((_, routeIndex) => routeIndex !== index))}
                                  className="rounded p-1 text-slate-400 transition-colors hover:text-red-600"
                                  title="Remove branch"
                                >
                                  <X size={14} />
                                </button>
                              </div>
                              <textarea
                                value={route.description}
                                onChange={(event) => updateAIRoute(index, 'description', event.target.value)}
                                placeholder="When should the router select this branch?"
                                rows={2}
                                className="w-full resize-y rounded-lg border border-slate-300 px-2 py-1.5 text-xs focus:ring-2 focus:ring-[var(--wf-accent)] outline-none"
                              />
                            </div>
                          ))}
                          <button
                            type="button"
                            onClick={() => updateAIRoutes([...aiRoutes, { name: '', description: '' }])}
                            className="inline-flex items-center gap-1 text-[10px] font-medium text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)]"
                          >
                            <Plus size={12} /> Add branch
                          </button>
                          {fieldErrorMsg('config.routes')}
                        </div>
                      ) : row.type === 'array' || row.type === 'object' ? (
                        <>
                          <textarea
                            value={structuredConfigurationValue(configurationValues[row.name], row.type)}
                            onChange={(e) => {
                              setConfigurationValues(prev => ({ ...prev, [row.name]: e.target.value }));
                              setFieldErrors(prev => ({ ...prev, [`config.${row.name}`]: '' }));
                            }}
                            placeholder={row.description || `JSON ${row.type}`}
                            rows={row.type === 'array' ? 9 : 6}
                            spellCheck={false}
                            className={`w-full px-2 py-1.5 text-xs font-mono border rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none resize-y ${fieldErrors[`config.${row.name}`] ? 'border-red-400 bg-red-50' : 'border-slate-300'}`}
                          />
                          {fieldErrorMsg(`config.${row.name}`)}
                        </>
                      ) : processorType === 'ai_router' && row.name === 'default_route' ? (
                        <>
                          <input
                            type="text"
                            value={typeof configurationValues.default_route === 'string'
                              ? configurationValues.default_route
                              : 'continue'}
                            onChange={(event) => {
                              setConfigurationValues((prev) => ({ ...prev, default_route: event.target.value }));
                              setFieldErrors((prev) => ({ ...prev, 'config.default_route': '' }));
                            }}
                            placeholder="continue"
                            className={`w-full px-2 py-1.5 text-xs border rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none ${fieldErrors['config.default_route'] ? 'border-red-400 bg-red-50' : 'border-slate-300'}`}
                          />
                          <p className="mt-1 text-[10px] text-slate-500">Must match one of the configured processor branches.</p>
                          {fieldErrorMsg('config.default_route')}
                        </>
                      ) : processorType === 'ai_router' && row.name === 'model' ? (
                        <>
                          <select
                            value={aiRouterModels.some((model) => model.value === configurationValues.model) ? String(configurationValues.model) : '__custom__'}
                            onChange={(event) => {
                              const model = event.target.value === '__custom__' ? '' : event.target.value;
                              setConfigurationValues((prev) => ({ ...prev, model }));
                              setFieldErrors((prev) => ({ ...prev, 'config.model': '' }));
                            }}
                            className={`w-full px-2 py-1.5 text-xs border rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none ${fieldErrors['config.model'] ? 'border-red-400 bg-red-50' : 'border-slate-300'}`}
                          >
                            {aiRouterModels.map((model) => (
                              <option key={model.value} value={model.value}>{model.label}</option>
                            ))}
                            <option value="__custom__">Custom model ID...</option>
                          </select>
                          {!aiRouterModels.some((model) => model.value === configurationValues.model) && (
                            <input
                              type="text"
                              value={typeof configurationValues.model === 'string' ? configurationValues.model : ''}
                              onChange={(event) => {
                                setConfigurationValues((prev) => ({ ...prev, model: event.target.value }));
                                setFieldErrors((prev) => ({ ...prev, 'config.model': '' }));
                              }}
                              placeholder={AI_ROUTER_DEFAULT_MODELS[aiRouterProvider]}
                              className="mt-2 w-full px-2 py-1.5 text-xs font-mono border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] outline-none"
                            />
                          )}
                          {fieldErrorMsg('config.model')}
                        </>
                      ) : (
                        <>
                          <input
                            type={row.type === 'number' ? 'number' : 'text'}
                            value={scalarConfigurationValue(configurationValues[row.name])}
                            onChange={(e) => {
                              const val = row.type === 'number' ? (e.target.value === '' ? '' : Number(e.target.value)) : e.target.value;
                              setConfigurationValues(prev => ({ ...prev, [row.name]: val }));
                              setFieldErrors(prev => ({ ...prev, [`config.${row.name}`]: '' }));
                            }}
                            placeholder={row.description || row.name}
                            className={`w-full px-2 py-1.5 text-xs border rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none ${fieldErrors[`config.${row.name}`] ? 'border-red-400 bg-red-50' : 'border-slate-300'}`}
                          />
                          {fieldErrorMsg(`config.${row.name}`)}
                        </>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>

          <div className="grid grid-cols-2 gap-6">
            <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
              <SchemaEditor
                label="Input Schema"
                rows={inputSchemaRows}
                onChange={setInputSchemaRows}
                error={fieldErrors.inputSchema}
                readOnly={isLambdaType(processorType) || isIntegrationType(processorType)}
              />
            </div>
            <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
              <SchemaEditor
                label="Output Schema"
                rows={outputSchemaRows}
                onChange={setOutputSchemaRows}
                error={fieldErrors.outputSchema}
                readOnly={isLambdaType(processorType) || isIntegrationType(processorType)}
              />
            </div>
          </div>

          <div className="bg-white rounded-xl shadow-sm border border-slate-200 p-6">
            <h2 className="text-sm font-semibold text-slate-900 mb-4">Documentation</h2>
            <textarea
              value={documentation}
              onChange={(e) => setDocumentation(e.target.value)}
              placeholder="URL or markdown reference for this processor's documentation"
              rows={3}
              readOnly={isLambdaType(processorType) || isIntegrationType(processorType)}
              className={`w-full px-3 py-2 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none resize-y ${isLambdaType(processorType) || isIntegrationType(processorType) ? 'bg-slate-50 text-slate-500 cursor-not-allowed' : ''}`}
            />
            <p className="mt-1 text-[10px] text-slate-400">Reference documentation for humans and AI agents</p>
          </div>
        </>
      )}
    </div>
  );
};

export default CreateProcessorPage;
