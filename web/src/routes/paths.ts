export const PATHS = {
  // Auth
  SIGN_IN: '/sign-in',
  SIGN_UP: '/sign-up',

  // Public marketing
  PRICING: '/pricing',
  KAFKA: '/kafka',
  OPEN_SOURCE: '/open-source',
  DOCS: '/docs',
  GUIDES: '/guides',
  GUIDE_PROCESSORS: '/guides/custom-processors',
  GUIDE_MCP: '/guides/mcp',
  GUIDE_SLACK_AGENT: '/guides/slack-ai-agent',
  GUIDE_WEBSITE_MONITOR: '/guides/website-monitor',
  GUIDE_ISSUE_TRIAGE: '/guides/issue-triage',
  GUIDE_PR_REVIEW: '/guides/pr-review',
  BLOG: '/blog',
  BLOG_POST: (slug: string) => `/blog/${slug}`,

  // App root
  APP: '/app',
  ADMIN: '/admin',

  // Workflows
  TRIGGER_WORKFLOW: '/app/trigger',
  WORKFLOW_DETAIL: (id: string) => `/app/workflows/${id}`,

  // Triggers
  TRIGGERS: '/app/triggers',
  TRIGGERS_NEW: '/app/triggers/new',
  TRIGGER_DETAIL: (id: string) => `/app/triggers/${id}`,
  TRIGGER_EDIT: (id: string) => `/app/triggers/${id}/edit`,

  // Processors
  PROCESSORS: '/app/processors',
  PROCESSORS_NEW: '/app/processors/new',
  PROCESSOR_DETAIL: (id: string) => `/app/processors/${id}`,
  PROCESSOR_EDIT: (id: string) => `/app/processors/${id}/edit`,

  // Configurations
  CONFIGURATIONS: '/app/configurations',
  CONFIGURATIONS_NEW: '/app/configurations/new',
  CONFIGURATION_EDIT: (id: string) => `/app/configurations/${id}`,

  // Other
  AGENT_ACCESS: '/app/agent-access',
  SECRETS: '/app/secrets',
  TEAMS: '/app/teams',
  TEAM_DETAIL: (id: string) => `/app/teams/${id}`,
  DOMAINS: '/app/domains',
  METRICS: '/app/metrics',
  APP_DOCS: '/app/docs',
  AI_ASSISTANT: '/app/ai-assistant',
} as const;

// App pages backed by hosted-only services (org directory, API keys, the AI
// chat backend, metrics). The local runtime hides them and redirects to the app.
export const CLOUD_ONLY_APP_PATHS: readonly string[] = [
  PATHS.METRICS,
  PATHS.TEAMS,
  PATHS.DOMAINS,
  PATHS.AGENT_ACCESS,
  PATHS.AI_ASSISTANT,
];
