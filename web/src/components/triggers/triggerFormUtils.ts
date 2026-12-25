import type { SecretValue } from '../../types/trigger';

export type TriggerType =
  | 'TRIGGER_TYPE_CRON'
  | 'TRIGGER_TYPE_WEBHOOK'
  | 'TRIGGER_TYPE_SLACK'
  | 'TRIGGER_TYPE_TELEGRAM'
  | 'TRIGGER_TYPE_INSTAGRAM'
  | 'TRIGGER_TYPE_SNAPCHAT'
  | 'TRIGGER_TYPE_WHATSAPP';

export type SecretSource = 'text' | 'k8s_secret_ref';

export type FieldErrors = Record<string, string>;

export type SecretEditorState = {
  source: SecretSource;
  text: string;
  k8sName: string;
  k8sKey: string;
};

export const EMPTY_SECRET_EDITOR: SecretEditorState = {
  source: 'text',
  text: '',
  k8sName: '',
  k8sKey: '',
};

export const TRIGGER_TYPE_OPTIONS: { value: TriggerType; label: string }[] = [
  { value: 'TRIGGER_TYPE_CRON', label: 'Cron' },
  { value: 'TRIGGER_TYPE_WEBHOOK', label: 'Webhook' },
  { value: 'TRIGGER_TYPE_SLACK', label: 'Slack' },
  { value: 'TRIGGER_TYPE_TELEGRAM', label: 'Telegram' },
  { value: 'TRIGGER_TYPE_INSTAGRAM', label: 'Instagram' },
  { value: 'TRIGGER_TYPE_SNAPCHAT', label: 'Snapchat' },
  { value: 'TRIGGER_TYPE_WHATSAPP', label: 'WhatsApp' },
];

export type TriggerTypeHelp = {
  summary: string;
  setupSteps: string[];
  docUrl: string;
  docLabel: string;
  eventExamples: string;
  entrypointFields?: { name: string; desc: string }[];
};

export const TRIGGER_TYPE_HELP: Record<string, TriggerTypeHelp> = {
  TRIGGER_TYPE_CRON: {
    summary: 'Run workflows on a recurring schedule using cron expressions.',
    setupSteps: [
      'Enter a cron expression (e.g., "0 9 * * MON-FRI" for 9 AM weekdays)',
      'Optionally set a timezone (defaults to UTC)',
      'Select the workflow configuration to trigger',
    ],
    docUrl: 'https://crontab.guru/',
    docLabel: 'Cron Expression Editor',
    eventExamples: '',
  },
  TRIGGER_TYPE_WEBHOOK: {
    summary: 'Receive events from any external service via HTTP POST to a unique webhook URL.',
    setupSteps: [
      'Create the trigger to get your webhook URL',
      'Optionally configure an HMAC secret for signature validation',
      'Paste the webhook URL into your external service (GitHub, Stripe, etc.)',
    ],
    docUrl: 'https://en.wikipedia.org/wiki/Webhook',
    docLabel: 'What are Webhooks?',
    eventExamples: 'push, pull_request, payment_intent.succeeded',
    entrypointFields: [
      { name: '(raw JSON body)', desc: 'The full webhook payload is passed as the entrypoint' },
    ],
  },
  TRIGGER_TYPE_SLACK: {
    summary: 'Trigger workflows from Slack events like messages, mentions, and reactions.',
    setupSteps: [
      'Create a Slack App at api.slack.com/apps and enable Event Subscriptions',
      'Copy the Signing Secret from Basic Information',
      'Create this trigger, then paste the webhook URL into Slack\'s Event Subscriptions URL',
      'Subscribe to bot events (e.g., app_mention, message.channels)',
    ],
    docUrl: 'https://api.slack.com/apis/events-api',
    docLabel: 'Slack Events API Docs',
    eventExamples: 'app_mention, message.channels, message.im, reaction_added',
    entrypointFields: [
      { name: 'text', desc: 'Message text' },
      { name: 'channel', desc: 'Channel ID' },
      { name: 'user', desc: 'Sender user ID' },
      { name: 'event_type', desc: 'Event type (e.g., message, app_mention)' },
      { name: 'team_id', desc: 'Slack team/workspace ID' },
      { name: 'event', desc: 'Full Slack event object' },
    ],
  },
  TRIGGER_TYPE_TELEGRAM: {
    summary: 'Trigger workflows from Telegram bot messages, commands, and callbacks.',
    setupSteps: [
      'Create a bot via @BotFather on Telegram and save the bot token',
      'Create this trigger to get your webhook URL',
      'Call the Telegram setWebhook API with your URL and secret_token',
      'Send a message to your bot to test',
    ],
    docUrl: 'https://core.telegram.org/bots/api#setwebhook',
    docLabel: 'Telegram Bot API: setWebhook',
    eventExamples: 'message, edited_message, callback_query, inline_query, channel_post',
    entrypointFields: [
      { name: 'text', desc: 'Message text' },
      { name: 'chat_id', desc: 'Chat ID' },
      { name: 'chat_type', desc: 'Chat type (private, group, supergroup, channel)' },
      { name: 'user_id', desc: 'Sender user ID' },
      { name: 'username', desc: 'Sender username' },
      { name: 'event_type', desc: 'Event type (message, callback_query, etc.)' },
      { name: 'update_id', desc: 'Telegram update ID' },
    ],
  },
  TRIGGER_TYPE_INSTAGRAM: {
    summary: 'Trigger workflows from Instagram messages, comments, and mentions via the Graph API.',
    setupSteps: [
      'Create a Facebook App at developers.facebook.com and add the Instagram product',
      'Configure the webhook subscription with your callback URL and verify token',
      'Subscribe to fields: messages, messaging_postbacks, comments',
      'The App Secret (from App Settings > Basic) is used for signature validation',
    ],
    docUrl: 'https://developers.facebook.com/docs/instagram-platform/webhooks',
    docLabel: 'Instagram Webhooks Docs',
    eventExamples: 'messages, messaging_postbacks, messaging_referrals, comments',
    entrypointFields: [
      { name: 'event_type', desc: 'Event type (messages, messaging_postbacks, comments)' },
      { name: 'sender_id', desc: 'Sender page-scoped ID' },
      { name: 'recipient_id', desc: 'Recipient page-scoped ID' },
      { name: 'object_type', desc: 'Object type (instagram)' },
      { name: 'entry', desc: 'First entry object from the payload' },
    ],
  },
  TRIGGER_TYPE_SNAPCHAT: {
    summary: 'Trigger workflows from Snapchat conversion events and ad account updates.',
    setupSteps: [
      'Set up a Snap Pixel or Conversions API in Snapchat Ads Manager',
      'Create API credentials in Business Manager > Business Settings',
      'Configure the webhook URL in your Snap event source',
      'Optionally filter by Snap App ID for multi-app setups',
    ],
    docUrl: 'https://developers.snap.com/api/marketing-api/Conversions-API/GetStarted',
    docLabel: 'Snapchat Conversions API Docs',
    eventExamples: 'PURCHASE, SIGN_UP, ADD_CART, CUSTOM_EVENT_1, PAGE_VIEW',
    entrypointFields: [
      { name: 'event_type', desc: 'Conversion event type' },
      { name: 'snap_app_id', desc: 'Snap App ID' },
      { name: 'pixel_id', desc: 'Snap Pixel ID' },
      { name: 'request_id', desc: 'Request ID' },
      { name: 'description', desc: 'Event description' },
    ],
  },
  TRIGGER_TYPE_WHATSAPP: {
    summary: 'Trigger workflows from WhatsApp messages and status updates via the Cloud API.',
    setupSteps: [
      'Create a Facebook App at developers.facebook.com and add the WhatsApp product',
      'Configure the webhook subscription with your callback URL and verify token',
      'Subscribe to message and status webhook fields',
      'The App Secret (from App Settings > Basic) is used for signature validation',
    ],
    docUrl: 'https://developers.facebook.com/docs/whatsapp/cloud-api/webhooks/components',
    docLabel: 'WhatsApp Webhooks Docs',
    eventExamples: 'messages, statuses',
    entrypointFields: [
      { name: 'text', desc: 'Message text (for text messages)' },
      { name: 'sender_id', desc: 'Sender phone number' },
      { name: 'phone_number_id', desc: 'Business phone number ID' },
      { name: 'display_phone_number', desc: 'Business display phone number' },
      { name: 'message_type', desc: 'Message type (text, image, audio, etc.)' },
      { name: 'event_type', desc: 'Webhook field (messages, statuses)' },
      { name: 'message_status', desc: 'Delivery status (sent, delivered, read)' },
    ],
  },
};

export const secretValueToEditorState = (sv?: SecretValue): SecretEditorState => {
  if (!sv) return { ...EMPTY_SECRET_EDITOR };
  if (sv.k8sSecretRef?.name) {
    return { source: 'k8s_secret_ref', text: '', k8sName: sv.k8sSecretRef.name, k8sKey: sv.k8sSecretRef.key || '' };
  }
  if (sv.text) {
    return { source: 'text', text: sv.text, k8sName: '', k8sKey: '' };
  }
  return { ...EMPTY_SECRET_EDITOR };
};

export const hasAnySecretInput = (state: SecretEditorState): boolean => {
  return !!(
    state.text.trim() ||
    state.k8sName.trim() ||
    state.k8sKey.trim()
  );
};

export const buildSecretValue = (state: SecretEditorState): SecretValue | undefined => {
  if (!hasAnySecretInput(state)) return undefined;

  if (state.source === 'text') {
    return { text: state.text.trim() };
  }
  return {
    k8sSecretRef: {
      name: state.k8sName.trim(),
      key: state.k8sKey.trim(),
    },
  };
};

export const validateSecretEditor = (state: SecretEditorState, required: boolean): string | null => {
  const hasInput = hasAnySecretInput(state);
  if (!required && !hasInput) return null;
  if (required && !hasInput) return 'Secret is required';

  if (state.source === 'text') {
    if (!state.text.trim()) return 'Secret text is required';
    return null;
  }
  if (!state.k8sName.trim()) return 'Kubernetes secret name is required';
  if (!state.k8sKey.trim()) return 'Kubernetes secret key is required';
  return null;
};
