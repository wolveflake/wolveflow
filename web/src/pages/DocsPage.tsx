import {
  ArrowRight,
  BookOpen,
  CheckCircle2,
  Clock,
  Cpu,
  Eye,
  FileText,
  GitBranch,
  GitMerge,
  Layers,
  Lock,
  Send,
  Shield,
  ShieldAlert,
  Sparkles,
  Split,
  Webhook,
  Zap,
} from 'lucide-react';
import { Link } from 'react-router-dom';
import { PATHS } from '../routes/paths';

const Section = ({ id, title, children }: { id: string; title: string; children: React.ReactNode }) => (
  <section id={id} className="mb-14 scroll-mt-24">
    <h2 className="text-2xl font-bold text-slate-900 mb-4 pb-2 border-b border-slate-200">{title}</h2>
    {children}
  </section>
);

const CodeBlock = ({ children, title }: { children: string; title?: string }) => (
  <div className="my-4">
    {title && <p className="text-xs font-mono text-slate-500 mb-1">{title}</p>}
    <pre className="bg-slate-950 text-slate-100 rounded-xl p-4 overflow-x-auto text-sm leading-relaxed">
      <code>{children}</code>
    </pre>
  </div>
);

const Card = ({ icon: Icon, title, children }: { icon: React.ElementType; title: string; children: React.ReactNode }) => (
  <div className="bg-white rounded-xl border border-slate-200 p-5 hover:shadow-md transition-shadow">
    <div className="flex items-center gap-2 mb-3">
      <div className="w-9 h-9 rounded-lg bg-indigo-50 flex items-center justify-center">
        <Icon className="w-4 h-4 text-indigo-600" />
      </div>
      <h3 className="font-semibold text-slate-900">{title}</h3>
    </div>
    <div className="text-sm text-slate-600 leading-relaxed">{children}</div>
  </div>
);

const Badge = ({ tone, children }: { tone: 'green' | 'amber' | 'red' | 'blue' | 'slate'; children: React.ReactNode }) => {
  const tones: Record<string, string> = {
    green: 'bg-emerald-100 text-emerald-800 border-emerald-200',
    amber: 'bg-amber-100 text-amber-800 border-amber-200',
    red: 'bg-rose-100 text-rose-800 border-rose-200',
    blue: 'bg-sky-100 text-sky-800 border-sky-200',
    slate: 'bg-slate-100 text-slate-700 border-slate-200',
  };

  return (
    <span className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-semibold ${tones[tone]}`}>
      {children}
    </span>
  );
};

const Callout = ({
  tone,
  title,
  children,
}: {
  tone: 'blue' | 'amber' | 'red' | 'green';
  title: string;
  children: React.ReactNode;
}) => {
  const tones: Record<string, string> = {
    blue: 'bg-sky-50 border-sky-200 text-sky-900',
    amber: 'bg-amber-50 border-amber-200 text-amber-900',
    red: 'bg-rose-50 border-rose-200 text-rose-900',
    green: 'bg-emerald-50 border-emerald-200 text-emerald-900',
  };

  return (
    <div className={`rounded-xl border p-4 text-sm ${tones[tone]}`}>
      <p className="font-semibold mb-1">{title}</p>
      <div className="leading-relaxed">{children}</div>
    </div>
  );
};

type ApiEndpoint = {
  method: 'GET' | 'POST' | 'PUT' | 'DELETE';
  path: string;
  access: string;
  desc: string;
};

const ApiTable = ({ rows }: { rows: ApiEndpoint[] }) => {
  const methodColors: Record<string, string> = {
    GET: 'bg-emerald-100 text-emerald-700',
    POST: 'bg-blue-100 text-blue-700',
    PUT: 'bg-amber-100 text-amber-700',
    DELETE: 'bg-rose-100 text-rose-700',
  };

  return (
    <div className="bg-white rounded-xl border border-slate-200 overflow-hidden">
      <div className="overflow-x-auto">
        <table className="w-full min-w-[720px] text-left">
          <thead className="bg-slate-50">
            <tr>
              <th className="py-2 px-3 text-xs font-semibold text-slate-500 uppercase">Method</th>
              <th className="py-2 px-3 text-xs font-semibold text-slate-500 uppercase">Path</th>
              <th className="py-2 px-3 text-xs font-semibold text-slate-500 uppercase">Access</th>
              <th className="py-2 px-3 text-xs font-semibold text-slate-500 uppercase">Notes</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={`${row.method}-${row.path}`} className="border-t border-slate-100 align-top">
                <td className="py-3 px-3">
                  <span className={`inline-block rounded px-2 py-0.5 text-xs font-bold ${methodColors[row.method]}`}>
                    {row.method}
                  </span>
                </td>
                <td className="py-3 px-3 font-mono text-sm text-slate-800">{row.path}</td>
                <td className="py-3 px-3 text-sm text-slate-600">{row.access}</td>
                <td className="py-3 px-3 text-sm text-slate-600">{row.desc}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
};

const navItems = [
  { href: '#start', label: 'Start Here', icon: Zap },
  { href: '#access', label: 'Access', icon: Lock },
  { href: '#supported', label: 'Supported', icon: CheckCircle2 },
  { href: '#compose', label: 'Compose', icon: Layers },
  { href: '#api', label: 'API', icon: BookOpen },
  { href: '#recipes', label: 'Recipes', icon: FileText },
  { href: '#operate', label: 'Operate', icon: Eye },
];

export const DocsPage = () => {
  return (
    <div className="max-w-5xl mx-auto">
      <div className="mb-10">
        <div className="flex items-center gap-3 mb-3">
          <div className="w-11 h-11 rounded-xl bg-indigo-600 flex items-center justify-center">
            <BookOpen className="w-5 h-5 text-white" />
          </div>
          <div>
            <h1 className="text-3xl font-bold text-slate-900">Wolveflake Docs</h1>
            <p className="text-sm text-slate-500">Build services without reverse-engineering the platform.</p>
          </div>
        </div>

        <p className="text-lg text-slate-600 max-w-3xl">
          Start with one service, one trigger, and one processor. The fastest successful path is:
          save a service config, attach a signed trigger, then watch executions in real time.
        </p>

        <div className="flex flex-wrap items-center gap-2 mt-4">
          <Badge tone="green">HTTP processors supported</Badge>
          <Badge tone="green">Delayed processors supported</Badge>
          <Badge tone="green">Integration processors supported</Badge>
          <Badge tone="green">AI branch routing</Badge>
          <Badge tone="green">Sub-workflows</Badge>
          <Badge tone="amber">Approval processor planned</Badge>
          <Badge tone="blue">Generic webhooks require a secret</Badge>
          <Badge tone="slate">Admin role required for control-plane writes</Badge>
        </div>

        <a
          href="/docs/ai-assistant-guide.md"
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex items-center gap-2 mt-3 text-sm text-indigo-600 hover:text-indigo-800 font-medium"
        >
          <FileText className="w-4 h-4" />
          View raw markdown guide
        </a>
      </div>

      <nav className="grid grid-cols-2 md:grid-cols-4 gap-3 mb-12">
        {navItems.map(({ href, label, icon: Icon }) => (
          <a
            key={href}
            href={href}
            className="flex items-center gap-2 px-4 py-3 bg-white rounded-xl border border-slate-200 hover:border-indigo-300 hover:shadow-sm transition-all text-sm font-medium text-slate-700 hover:text-indigo-700"
          >
            <Icon className="w-4 h-4" />
            {label}
          </a>
        ))}
      </nav>

      <Section id="start" title="Start Here">
        <div className="grid md:grid-cols-3 gap-4 mb-6">
          <Card icon={Cpu} title="1. Create Or Reuse A Processor">
            Use an inline HTTP processor for the fastest start. Save reusable processors once your team wants
            shared configs or managed secrets.
          </Card>
          <Card icon={GitBranch} title="2. Save A Service Config">
            A service is a DAG of steps. Step <code className="text-xs bg-slate-100 px-1 rounded">0</code> is the
            entrypoint, so your first real step usually depends on <code className="text-xs bg-slate-100 px-1 rounded">[0]</code>.
          </Card>
          <Card icon={Webhook} title="3. Attach A Trigger">
            For public ingress, create a signed webhook trigger. For internal launches, call
            <code className="text-xs bg-slate-100 px-1 rounded ml-1">/v1/workflows/trigger</code>.
          </Card>
        </div>

        <Callout tone="blue" title="Recommended first build">
          Build a generic webhook trigger that invokes one HTTP step. It exercises the core system end to end
          without requiring saved processors or multi-step orchestration.
        </Callout>

        <div className="mt-4 space-y-4">
          <Callout tone="green" title="Writing your own processor?">
            The{' '}
            <Link to={PATHS.GUIDE_PROCESSORS} className="font-semibold underline hover:text-emerald-700">
              Build your own processor guide
            </Link>{' '}
            covers the request contract, free hosting options (Cloudflare Workers, Cloud Run), local development
            with a tunnel, and how to register the endpoint as a capability.
          </Callout>
          <Callout tone="blue" title="Working from Claude Code or Cursor?">
            The{' '}
            <Link to={PATHS.GUIDE_MCP} className="font-semibold underline hover:text-sky-700">
              Connect your agent guide
            </Link>{' '}
            covers the MCP endpoint at <code className="bg-sky-100 px-1 rounded">/mcp</code>: API keys from the
            Agent Access page, client setup, the tool reference, and the propose → run once → apply flow.
          </Callout>
          <Callout tone="blue" title="Want a working example first?">
            The{' '}
            <Link to={PATHS.GUIDE_SLACK_AGENT} className="font-semibold underline hover:text-sky-700">
              Slack AI agent guide
            </Link>{' '}
            builds a bot that answers Slack mentions with ChatGPT and replies in-thread — Slack app setup,
            managed secrets, a Slack trigger, and a workflow your agent assembles over MCP.
          </Callout>
        </div>
        <p className="text-sm text-slate-500">
          More step-by-step walkthroughs live under{' '}
          <Link to={PATHS.GUIDES} className="font-semibold text-indigo-600 underline hover:text-indigo-700">
            Guides
          </Link>
          .
        </p>
      </Section>

      <Section id="access" title="Access Model">
        <div className="grid md:grid-cols-3 gap-4 mb-6">
          <Card icon={Webhook} title="Public Signed Webhooks">
            <div className="flex flex-wrap gap-2 mb-2">
              <Badge tone="blue">No sign-in token</Badge>
              <Badge tone="red">Signature required</Badge>
            </div>
            Webhook endpoints are public ingress points. Generic webhooks must include a configured secret and a
            matching <code className="text-xs bg-slate-100 px-1 rounded">X-Webhook-Signature</code> header.
          </Card>
          <Card icon={Eye} title="Authenticated Reads And Runs">
            <div className="flex flex-wrap gap-2 mb-2">
              <Badge tone="green">Signed-in JWT</Badge>
              <Badge tone="slate">Current org required</Badge>
            </div>
            Authenticated users can browse services and trigger them through the app. Reads are tenant-scoped and
            tied to the active organization of the signed-in user.
          </Card>
          <Card icon={Shield} title="Admin Control Plane">
            <div className="flex flex-wrap gap-2 mb-2">
              <Badge tone="amber">Admin or owner</Badge>
            </div>
            Secrets, processors, service configuration writes, trigger management, service cancel/retry, and usage
            inspection are currently admin-only operations.
          </Card>
        </div>

        <Callout tone="amber" title="Important">
          If a page says <strong>requires admin role</strong>, the backend did that intentionally. The UI is not the
          source of truth for permissions anymore.
        </Callout>
      </Section>

      <Section id="supported" title="Supported Today">
        <div className="grid md:grid-cols-2 gap-4">
          <Card icon={CheckCircle2} title="Processors That Work">
            <div className="flex flex-wrap gap-2 mb-3">
              <Badge tone="green">HttpProcessor</Badge>
              <Badge tone="green">DelayedProcessor</Badge>
              <Badge tone="green">IntegrationProcessor</Badge>
              <Badge tone="amber">Approval planned</Badge>
            </div>
            <p className="mb-2">
              HTTP, delayed, and integration processors all execute today. An integration processor names a
              registry key and an operation; the platform supplies the connector URL and token refresh, so you
              do not host a lambda for it.
            </p>
            <p className="mb-2">
              Registry keys:{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">slack</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">telegram</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">chatgpt</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">claude</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">ai_router</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">dropbox</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">instagram</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">instagram_poster</code>,{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">snapchat</code>.
            </p>
            Approval processors are modeled in the schema and UI, but the runtime still returns
            <code className="text-xs bg-slate-100 px-1 rounded ml-1">Unimplemented</code>.
          </Card>

          <Card icon={Send} title="Trigger Types">
            <div className="flex flex-wrap gap-2 mb-3">
              <Badge tone="green">Cron</Badge>
              <Badge tone="green">Webhook</Badge>
              <Badge tone="green">Slack</Badge>
              <Badge tone="green">Telegram</Badge>
              <Badge tone="green">Instagram</Badge>
              <Badge tone="green">Snapchat</Badge>
              <Badge tone="green">WhatsApp</Badge>
            </div>
            Public webhook-style integrations work, but the right secret field differs by provider. Use the trigger
            creation UI when possible so you do not have to remember each field name.
          </Card>

          <Card icon={Clock} title="Execution Model">
            Fan-out, fan-in, retries, and delayed steps are the baseline. On top of those the engine supports
            conditional branching, quorum fan-in, per-step failure policies, and nested sub-workflows — see{' '}
            <a href="#compose" className="font-semibold text-indigo-600 underline hover:text-indigo-700">Compose</a>.
            Use <code className="text-xs bg-slate-100 px-1 rounded">input_mappings</code> to shape downstream step
            input instead of hand-writing payload glue in every lambda.
          </Card>

          <Card icon={Lock} title="Durability">
            <div className="flex flex-wrap gap-2 mb-3">
              <Badge tone="slate">Deployment-dependent</Badge>
            </div>
            <code className="text-xs bg-slate-100 px-1 rounded">is_durable: true</code> is intended for a deployment
            with durable storage. Do not assume every local or legacy server mode provides the same
            durability behavior.
          </Card>
        </div>
      </Section>

      <Section id="compose" title="Compose: Beyond A Linear DAG">
        <p className="text-slate-600 mb-5">
          Everything above describes one step after another. The engine also decides <em>which</em> steps run,
          how many inputs are enough, what happens when a step fails, and can expand a step into a whole nested
          service at runtime.
        </p>

        <div className="grid md:grid-cols-2 gap-4 mb-8">
          <Card icon={Split} title="Conditional Branching">
            A step can pick exactly one downstream path. Replace <code className="text-xs bg-slate-100 px-1 rounded">inputs</code>{' '}
            with typed <code className="text-xs bg-slate-100 px-1 rounded">dependencies</code> and name the branch that
            activates each edge. Unselected arms never come into existence.
          </Card>
          <Card icon={Sparkles} title="AI Router">
            An LLM makes the branch decision. Configure named routes on the processor; the model picks one by name.
            Supports OpenAI and Anthropic, with a <code className="text-xs bg-slate-100 px-1 rounded">default_route</code>{' '}
            so a failed model call still resolves.
          </Card>
          <Card icon={Layers} title="Sub-Workflows">
            A step can expand into a whole nested service — referenced by ID, inlined in the step, or{' '}
            <strong>returned by the lambda at runtime</strong>. The parent step waits for the child to finish,
            then continues.
          </Card>
          <Card icon={GitMerge} title="Quorum Fan-In">
            <code className="text-xs bg-slate-100 px-1 rounded">min_ready_inputs: 2</code> activates a step as soon as
            2 of its inputs finish, instead of waiting for all of them. Late inputs still run; their output is just
            not part of this step&apos;s payload.
          </Card>
          <Card icon={ShieldAlert} title="Failure Policies">
            <code className="text-xs bg-slate-100 px-1 rounded">on_failure</code> decides what a permanently failed
            step does: <Badge tone="red">FAIL</Badge> the run (default), <Badge tone="amber">SKIP</Badge> it so fan-in
            continues, or complete it with a <Badge tone="blue">DEFAULT_OUTPUT</Badge> so downstream mappings resolve.
          </Card>
          <Card icon={Shield} title="Domains And Teams">
            A processor belongs to a <code className="text-xs bg-slate-100 px-1 rounded">domain</code>; a service is
            stamped with the authoring <code className="text-xs bg-slate-100 px-1 rounded">team</code>. A service may
            call any processor in a domain its team owns — anything else needs an explicit grant.
          </Card>
        </div>

        <h3 className="text-lg font-semibold text-slate-900 mb-2">Branching With An AI Router</h3>
        <p className="text-sm text-slate-600 mb-2">
          The branch catalog lives on the <strong>processor</strong>. Steps bind a branch by name on their dependency edge.
        </p>
        <CodeBlock title="Processor: declare the routes">{`POST /v1/processors
{
  "processor": {
    "id": "triage-router",
    "integration": { "integration": "ai_router", "operation": "route" },
    "configuration_values": {
      "provider": "anthropic",
      "instruction": "Classify the incoming issue.",
      "routes": [
        { "name": "bug",     "description": "A defect report" },
        { "name": "feature", "description": "A feature request" }
      ],
      "default_route": "continue"
    },
    "secret_configuration_values": {
      "api_key": { "k8s_secret_ref": { "name": "ai-keys", "key": "anthropic" } }
    }
  }
}`}</CodeBlock>

        <CodeBlock title="Service: bind each branch to a target step">{`{
  "id": "issue-triage",
  "steps": [
    { "id": 1, "name": "classify", "inputs": [0], "processor_id": "triage-router" },

    {
      "id": 2, "name": "handle_bug",
      "dependencies": [{ "step_id": 1, "branches": ["bug"] }],
      "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/bug" }] } }
    },
    {
      "id": 3, "name": "handle_feature",
      "dependencies": [{ "step_id": 1, "branches": ["feature"] }],
      "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/feature" }] } }
    }
  ],
  "result_step_ids": [2, 3]
}`}</CodeBlock>

        <Callout tone="amber" title="Every arm needs its own tail">
          Only the selected arm&apos;s steps are ever created, so a single shared fan-in step placed downstream of
          several arms waits forever. Give each arm its own terminating step.
          <code className="bg-amber-100 px-1 rounded ml-1">min_ready_inputs</code> does not rescue this — quorum
          fan-in rejects branch-gated dependencies. Completion is branch-aware: result steps on arms that were not
          taken are excluded rather than waited for.
        </Callout>

        <h3 className="text-lg font-semibold text-slate-900 mt-10 mb-2">Sub-Workflows</h3>
        <p className="text-sm text-slate-600 mb-2">
          A step expands into a nested service. The configuration can come from three places, in priority order:
        </p>
        <div className="bg-white rounded-xl border border-slate-200 p-5 mb-4 text-sm text-slate-600">
          <ol className="list-decimal ml-5 space-y-2">
            <li>
              <strong>Returned by the lambda at runtime</strong> — the step&apos;s processor responds with a workflow
              configuration, so the shape of the run is decided while it executes. This is how open-ended services
              expand themselves instead of being fully drawn up front.
            </li>
            <li>
              <strong>Inlined on the step</strong> — <code className="text-xs bg-slate-100 px-1 rounded">workflow_cfg</code>{' '}
              holds a full definition, registered automatically on first use.
            </li>
            <li>
              <strong>Referenced by ID</strong> — <code className="text-xs bg-slate-100 px-1 rounded">workflow_cfg_id</code>{' '}
              points at a saved service.
            </li>
          </ol>
        </div>
        <CodeBlock title="Static sub-workflow by reference">{`{
  "id": 2,
  "name": "run_refund_pipeline",
  "inputs": [1],
  "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/prepare" }] } },
  "workflow_cfg_id": "refund-approval-service"
}`}</CodeBlock>
        <Callout tone="blue" title="The child's entry event is the parent step's output">
          They deliberately share an event id. A field the parent step returned as{' '}
          <code className="bg-sky-100 px-1 rounded">post_id</code> is readable in the child as{' '}
          <code className="bg-sky-100 px-1 rounded">entry.post_id</code> — with no{' '}
          <code className="bg-sky-100 px-1 rounded">result</code> wrapper, because that output <em>is</em> the entry
          event. A parent step with no output of its own gets a synthesized entry instead.
        </Callout>

        <h3 className="text-lg font-semibold text-slate-900 mt-10 mb-2">Failure Policies</h3>
        <CodeBlock>{`{
  "id": 3,
  "name": "publish",
  "inputs": [2],
  "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/publish" }] } },
  "on_failure": {
    "action": "FAILURE_ACTION_DEFAULT_OUTPUT",
    "default_output": { "external_post_id": "" }
  }
}`}</CodeBlock>
        <Callout tone="amber" title="There is no &quot;run this step only on failure&quot;">
          <code className="bg-amber-100 px-1 rounded">on_failure</code> has no conditional branching on a value. To
          fork on success versus failure, use <code className="bg-amber-100 px-1 rounded">DEFAULT_OUTPUT</code> to turn
          the failure into a recognisable value, then follow it with a branching processor that turns that value back
          into a branch.
        </Callout>

        <h3 className="text-lg font-semibold text-slate-900 mt-10 mb-3">Rules That Cost A Failed Run To Discover</h3>
        <div className="bg-white rounded-xl border border-slate-200 p-5 text-sm text-slate-600">
          <ul className="space-y-3">
            <li>
              <strong className="text-slate-900">A step&apos;s output is exactly what its processor returned.</strong>{' '}
              Built-in integrations wrap theirs in <code className="text-xs bg-slate-100 px-1 rounded">result</code>, so
              read them as <code className="text-xs bg-slate-100 px-1 rounded">stepname.result.field</code>. A custom
              processor returning <code className="text-xs bg-slate-100 px-1 rounded">{'{"post_id": "po-1"}'}</code> is
              read as <code className="text-xs bg-slate-100 px-1 rounded">stepname.post_id</code>.
            </li>
            <li>
              <strong className="text-slate-900">A step can only read its own direct inputs.</strong>{' '}
              Naming a step that is not in this step&apos;s <code className="text-xs bg-slate-100 px-1 rounded">inputs</code>{' '}
              silently fails to resolve. If a tail step needs the trigger payload, list{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">0</code> in its inputs.
            </li>
            <li>
              <strong className="text-slate-900">The branch catalog lives on the processor, not the step.</strong>{' '}
              A missing catalog reports <code className="text-xs bg-slate-100 px-1 rounded">branch X is not configured
              on a downstream dependency</code>, which points at the dependency while the fix belongs on the processor.
            </li>
            <li>
              <strong className="text-slate-900">Steps cannot supply literals.</strong>{' '}
              Every value a step reads comes from some step&apos;s output. A constant the service needs must arrive in
              the trigger entrypoint or be returned by an earlier step.
            </li>
            <li>
              <strong className="text-slate-900">Use <code className="text-xs bg-slate-100 px-1 rounded">inputs</code> or{' '}
              <code className="text-xs bg-slate-100 px-1 rounded">dependencies</code>, never both</strong> on the same step.
            </li>
          </ul>
        </div>
      </Section>

      <Section id="api" title="API Reference">
        <p className="text-sm text-slate-600 mb-4">
          Public HTTP endpoints live under <code className="text-xs bg-slate-100 px-1 rounded">/v1/*</code>. Use a
          sign-in token for authenticated app calls. Use signed webhook requests for public ingress.
        </p>

        <h3 className="text-lg font-semibold text-slate-900 mb-3">Services</h3>
        <ApiTable
          rows={[
            { method: 'POST', path: '/v1/workflows/trigger', access: 'Authenticated org user', desc: 'Start a new workflow execution.' },
            { method: 'GET', path: '/v1/workflows', access: 'Authenticated org user', desc: 'List workflow executions for the current org.' },
            { method: 'GET', path: '/v1/workflows/{workflow_id}', access: 'Authenticated org user', desc: 'Get a single workflow execution.' },
            { method: 'GET', path: '/v1/workflow/state/{workflow_id}/stream', access: 'Authenticated org user', desc: 'Stream workflow state updates over SSE.' },
            { method: 'POST', path: '/v1/workflows/{workflow_id}/cancel', access: 'Admin or owner', desc: 'Cancel a running workflow.' },
            { method: 'POST', path: '/v1/workflows/{workflow_id}/retry', access: 'Admin or owner', desc: 'Retry a workflow as a new execution.' },
            { method: 'POST', path: '/v1/workflows/{workflow_id}/pause', access: 'Admin or owner', desc: 'Stop activating new steps without ending the run. In-flight steps finish.' },
            { method: 'POST', path: '/v1/workflows/{workflow_id}/resume', access: 'Admin or owner', desc: 'Return a paused run to IN_PROGRESS and activate any steps that became ready.' },
          ]}
        />

        <h3 className="text-lg font-semibold text-slate-900 mb-3 mt-8">Service Configurations</h3>
        <ApiTable
          rows={[
            { method: 'GET', path: '/v1/configs/workflow/{workflow_cfg_id}', access: 'Authenticated org user', desc: 'Read one saved workflow configuration.' },
            { method: 'POST', path: '/v1/configs/workflow', access: 'Admin or owner', desc: 'Create or update a workflow configuration.' },
            { method: 'DELETE', path: '/v1/configs/workflow/{workflow_cfg_id}', access: 'Admin or owner', desc: 'Delete a workflow configuration.' },
          ]}
        />

        <h3 className="text-lg font-semibold text-slate-900 mb-3 mt-8">Triggers</h3>
        <ApiTable
          rows={[
            { method: 'POST', path: '/v1/triggers', access: 'Admin or owner', desc: 'Create a trigger.' },
            { method: 'GET', path: '/v1/triggers', access: 'Authenticated org user', desc: 'List triggers for the current org.' },
            { method: 'GET', path: '/v1/triggers/{trigger_id}', access: 'Authenticated org user', desc: 'Get one trigger with runtime information.' },
            { method: 'PUT', path: '/v1/triggers/{trigger_id}', access: 'Admin or owner', desc: 'Update a trigger.' },
            { method: 'DELETE', path: '/v1/triggers/{trigger_id}', access: 'Admin or owner', desc: 'Delete a trigger.' },
            { method: 'POST', path: '/v1/triggers/{trigger_id}/enable', access: 'Admin or owner', desc: 'Enable a trigger.' },
            { method: 'POST', path: '/v1/triggers/{trigger_id}/disable', access: 'Admin or owner', desc: 'Disable a trigger.' },
            { method: 'POST', path: '/v1/triggers/{trigger_id}/trigger', access: 'Admin or owner', desc: 'Manually fire a trigger for testing.' },
          ]}
        />

        <h3 className="text-lg font-semibold text-slate-900 mb-3 mt-8">Processors</h3>
        <ApiTable
          rows={[
            { method: 'GET', path: '/v1/processors', access: 'Authenticated org user', desc: 'List saved processors.' },
            { method: 'GET', path: '/v1/processors/{processor_id}', access: 'Authenticated org user', desc: 'Get one saved processor.' },
            { method: 'POST', path: '/v1/processors', access: 'Admin or owner', desc: 'Create a processor.' },
            { method: 'PUT', path: '/v1/processors/{processor_id}', access: 'Admin or owner', desc: 'Update a processor.' },
            { method: 'DELETE', path: '/v1/processors/{processor_id}', access: 'Admin or owner', desc: 'Delete a processor.' },
          ]}
        />

        <h3 className="text-lg font-semibold text-slate-900 mb-3 mt-8">Secrets And Usage</h3>
        <ApiTable
          rows={[
            { method: 'POST', path: '/v1/secrets/upsert', access: 'Admin or owner', desc: 'Create or update a managed Kubernetes secret.' },
            { method: 'GET', path: '/v1/secrets', access: 'Admin or owner', desc: 'List managed secret metadata for the current org.' },
            { method: 'DELETE', path: '/v1/secrets/{name}', access: 'Admin or owner', desc: 'Delete a managed secret.' },
            { method: 'GET', path: '/v1/ratelimit/usage/{org_id}', access: 'Admin or owner', desc: 'Inspect rate-limit and quota usage for the current org.' },
          ]}
        />

        <Callout tone="red" title="Not a public integration surface">
          The backend has internal-style endpoints such as secret resolution and rate-limit allow checks. Do not build
          customer integrations on those endpoints.
        </Callout>
      </Section>

      <Section id="recipes" title="Recipes">
        <p className="text-slate-600 mb-5">
          These examples are optimized for the current product behavior, not for the broadest possible API surface.
        </p>

        <h3 className="text-lg font-semibold text-slate-900 mb-2">1. Signed Generic Webhook</h3>
        <p className="text-sm text-slate-600 mb-2">
          This is the best first recipe because it matches how production webhook ingress works today.
        </p>

        <CodeBlock title="Create service config">{`POST /v1/configs/workflow
{
  "workflow_cfg": {
    "id": "signed-webhook-demo",
    "name": "Signed Webhook Demo",
    "steps": [
      {
        "id": 1,
        "name": "forward_payload",
        "inputs": [0],
        "processor": {
          "http": {
            "lambdas": [{ "url": "https://your-api.example.com/process" }],
            "max_retries": 2,
            "max_execution_time_ms": 30000
          }
        },
        "input_mappings": {
          "payload": "entry"
        }
      }
    ],
    "result_step_ids": [1]
  }
}`}</CodeBlock>

        <CodeBlock title="Create signed webhook trigger">{`POST /v1/triggers
{
  "trigger": {
    "name": "Signed Generic Webhook",
    "type": "TRIGGER_TYPE_WEBHOOK",
    "webhook_config": {
      "webhook_type": "generic",
      "secret": { "text": "replace-me-in-production" }
    },
    "workflow_cfg_id": "signed-webhook-demo"
  }
}`}</CodeBlock>

        <CodeBlock title="Send a valid webhook request">{`BODY='{"message":"hello from webhook"}'
SIG=$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac 'replace-me-in-production' -hex | sed 's/^.* //')

curl -X POST https://<your-host>/v1/webhooks/{trigger_id} \\
  -H "Content-Type: application/json" \\
  -H "X-Webhook-Signature: sha256=$SIG" \\
  -d "$BODY"`}</CodeBlock>

        <Callout tone="amber" title="Use managed secrets for production">
          Inline <code className="bg-amber-100 px-1 rounded">text</code> secrets are fine for local setup and demos.
          In production, create a managed secret and reference it from the trigger or processor.
        </Callout>

        <h3 className="text-lg font-semibold text-slate-900 mt-10 mb-2">2. Parallel Fan-Out / Fan-In</h3>
        <p className="text-sm text-slate-600 mb-2">
          Use this pattern when you need two independent steps to run in parallel and one final step to merge results.
        </p>
        <CodeBlock>{`{
  "id": "parallel-pipeline",
  "name": "Parallel Validation + Enrichment",
  "steps": [
    {
      "id": 1,
      "name": "validate",
      "inputs": [0],
      "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/validate" }] } }
    },
    {
      "id": 2,
      "name": "enrich",
      "inputs": [0],
      "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/enrich" }] } }
    },
    {
      "id": 3,
      "name": "combine",
      "inputs": [1, 2],
      "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/combine" }] } },
      "input_mappings": {
        "validation_result": "validate.result",
        "enrichment_data": "enrich.data"
      }
    }
  ],
  "result_step_ids": [3]
}`}</CodeBlock>

        <h3 className="text-lg font-semibold text-slate-900 mt-10 mb-2">3. Delay Before Follow-Up</h3>
        <CodeBlock>{`{
  "id": "delayed-followup",
  "name": "Process Then Follow Up",
  "steps": [
    {
      "id": 1,
      "name": "process",
      "inputs": [0],
      "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/process" }] } }
    },
    {
      "id": 2,
      "name": "wait",
      "inputs": [1],
      "processor": { "delayed": { "duration_ms": 300000 } }
    },
    {
      "id": 3,
      "name": "followup",
      "inputs": [2],
      "processor": { "http": { "lambdas": [{ "url": "https://api.example.com/followup" }] } }
    }
  ],
  "result_step_ids": [3]
}`}</CodeBlock>
      </Section>

      <Section id="operate" title="Operate And Troubleshoot">
        <div className="grid md:grid-cols-2 gap-4 mb-6">
          <Card icon={Eye} title="Monitor">
            Use <code className="text-xs bg-slate-100 px-1 rounded">GET /v1/workflows</code> for recent executions,
            <code className="text-xs bg-slate-100 px-1 rounded ml-1">GET /v1/workflows/{'{id}'}</code> for a snapshot,
            and SSE for live updates.
          </Card>
          <Card icon={Shield} title="Common Errors">
            <div className="space-y-2">
              <div><strong>requires admin role</strong>: your token is valid, but your current org role is not admin/owner.</div>
              <div><strong>Trigger secret is required</strong>: generic webhook triggers must have a configured secret.</div>
              <div><strong>Unimplemented</strong>: you likely configured an approval processor.</div>
            </div>
          </Card>
        </div>

        <CodeBlock title="Service lifecycle endpoints">{`GET  /v1/workflows
GET  /v1/workflows/{workflow_id}
GET  /v1/workflow/state/{workflow_id}/stream
POST /v1/workflows/{workflow_id}/cancel
POST /v1/workflows/{workflow_id}/retry
POST /v1/workflows/{workflow_id}/pause
POST /v1/workflows/{workflow_id}/resume`}</CodeBlock>
      </Section>

      <Section id="next" title="Next Steps">
        <div className="grid md:grid-cols-4 gap-4">
          <Link
            to={PATHS.CONFIGURATIONS}
            className="flex items-center justify-between px-4 py-3 bg-white rounded-xl border border-slate-200 hover:border-indigo-300 hover:shadow-sm transition-all text-sm font-medium text-slate-700 hover:text-indigo-700"
          >
            <span className="flex items-center gap-2"><GitBranch className="w-4 h-4" /> Services</span>
            <ArrowRight className="w-4 h-4" />
          </Link>
          <Link
            to={PATHS.PROCESSORS}
            className="flex items-center justify-between px-4 py-3 bg-white rounded-xl border border-slate-200 hover:border-indigo-300 hover:shadow-sm transition-all text-sm font-medium text-slate-700 hover:text-indigo-700"
          >
            <span className="flex items-center gap-2"><Cpu className="w-4 h-4" /> Processors</span>
            <ArrowRight className="w-4 h-4" />
          </Link>
          <Link
            to={PATHS.SECRETS}
            className="flex items-center justify-between px-4 py-3 bg-white rounded-xl border border-slate-200 hover:border-indigo-300 hover:shadow-sm transition-all text-sm font-medium text-slate-700 hover:text-indigo-700"
          >
            <span className="flex items-center gap-2"><Lock className="w-4 h-4" /> Secrets</span>
            <ArrowRight className="w-4 h-4" />
          </Link>
        </div>
      </Section>
    </div>
  );
};

export default DocsPage;
