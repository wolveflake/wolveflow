// Frontend mirror of go/integrations/registry.go.
// Keep these in sync — when adding a new integration, update both files.
//
// Used by:
//   - CreateProcessorPage to render the integration-specific form
//   - ProcessorDetailPage to render the token-health badge
//
// The backend is the source of truth at runtime — this file just declares
// what the form should show before the user saves.

export type RefreshStrategy = 'NONE' | 'OAUTH2_REFRESH' | 'CUSTOM_LONG_LIVED';

export interface IntegrationFieldSchema {
  type: 'string' | 'text' | 'secret' | 'number' | 'boolean' | 'object' | 'array';
  required: boolean;
  description: string;
}

export interface IntegrationDefinition {
  name: string;
  displayName: string;
  // The default operation pre-selected in the form. The user can edit JSON if
  // they want a different operation from the same integration.
  defaultOperation: string;
  // Other valid operations the connector accepts (used for the operation
  // dropdown when we add one).
  operations: string[];
  configSchema: Record<string, IntegrationFieldSchema>;
  secretSchema: Record<string, IntegrationFieldSchema>;
  refreshStrategy: RefreshStrategy;
  // Where the user can obtain a token. Rendered as a "How to get this token"
  // link beside the access_token field.
  tokenHelpUrl: string;
  tokenHelpLabel: string;
}

const fieldStr = (required: boolean, description: string): IntegrationFieldSchema => ({
  type: 'string',
  required,
  description,
});

const fieldSecret = (required: boolean, description: string): IntegrationFieldSchema => ({
  type: 'secret',
  required,
  description,
});

const fieldText = (required: boolean, description: string): IntegrationFieldSchema => ({
  type: 'text',
  required,
  description,
});

export const INTEGRATIONS: Record<string, IntegrationDefinition> = {
  dropbox: {
    name: 'dropbox',
    displayName: 'Dropbox',
    defaultOperation: 'list_folder_with_links',
    operations: ['list_folder', 'get_temporary_link', 'list_folder_with_links'],
    configSchema: {},
    secretSchema: {
      access_token: fieldSecret(true, 'Dropbox short-lived access token (4hr expiry).'),
      refresh_token: fieldSecret(false, 'Dropbox refresh token. Required for auto-refresh.'),
      client_id: fieldSecret(false, 'Dropbox app key. Required for auto-refresh.'),
      client_secret: fieldSecret(false, 'Dropbox app secret. Required for auto-refresh.'),
    },
    refreshStrategy: 'OAUTH2_REFRESH',
    tokenHelpUrl: 'https://www.dropbox.com/developers/apps',
    tokenHelpLabel: 'Dropbox App Console',
  },
  instagram_poster: {
    name: 'instagram_poster',
    displayName: 'Instagram (Post)',
    defaultOperation: 'post_batch',
    operations: ['post_image', 'post_batch'],
    configSchema: {
      ig_user_id: fieldStr(true, 'Instagram Business/Creator account ID (numeric). From Graph API Explorer: /me/accounts → instagram_business_account.'),
    },
    secretSchema: {
      access_token: fieldSecret(true, 'Instagram long-lived access token (~60 day expiry).'),
    },
    refreshStrategy: 'CUSTOM_LONG_LIVED',
    tokenHelpUrl: 'https://developers.facebook.com/tools/explorer/',
    tokenHelpLabel: 'Graph API Explorer',
  },
  ai_router: {
    name: 'ai_router',
    displayName: 'AI Router',
    defaultOperation: 'route',
    operations: ['route'],
    configSchema: {
      provider: fieldStr(false, 'AI provider: openai or anthropic.'),
      model: fieldStr(false, 'Provider-specific model used for routing.'),
      instruction: fieldText(true, 'General routing policy applied to every branch decision.'),
      routes: {
        type: 'array',
        required: true,
        description: 'Named branches with descriptions explaining when each should be selected.',
      },
      default_route: fieldStr(false, 'Fallback branch name when the model call fails. Defaults to "continue".'),
    },
    secretSchema: {
      api_key: fieldSecret(true, 'API key for the selected AI provider.'),
    },
    refreshStrategy: 'NONE',
    tokenHelpUrl: 'https://platform.openai.com/api-keys',
    tokenHelpLabel: 'OpenAI API Keys',
  },
};

export const integrationNames = (): string[] => Object.keys(INTEGRATIONS);
export const getIntegration = (name: string): IntegrationDefinition | undefined =>
  INTEGRATIONS[name];
