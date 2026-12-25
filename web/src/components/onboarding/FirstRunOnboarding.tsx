import { Workflow, KeyRound, Cpu, Settings, Clock, Zap, BookOpen, Bot, ArrowRight } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { Button } from '../common';
import { PATHS } from '../../routes/paths';

type OnboardingStep = {
  title: string;
  description: string;
  icon: LucideIcon;
  actionLabel: string;
  path: string;
};

const onboardingSteps: OnboardingStep[] = [
  {
    title: 'Create processors',
    description: 'Define the reusable work units your workflows will run.',
    icon: Cpu,
    actionLabel: 'Open Processors',
    path: PATHS.PROCESSORS,
  },
  {
    title: 'Add credentials if needed',
    description: 'Store API keys and tokens once a processor needs them.',
    icon: KeyRound,
    actionLabel: 'Open Secrets',
    path: PATHS.SECRETS,
  },
  {
    title: 'Build a workflow',
    description: 'Connect processors into the automation you want to execute.',
    icon: Settings,
    actionLabel: 'Create Workflow',
    path: PATHS.CONFIGURATIONS_NEW,
  },
  {
    title: 'Run and automate',
    description: 'Start a manual run to verify the workflow before it runs unattended.',
    icon: Zap,
    actionLabel: 'Execute',
    path: PATHS.TRIGGER_WORKFLOW,
  },
  {
    title: 'Add triggers',
    description: 'Schedule workflows or start them from external events once your workflow is working.',
    icon: Clock,
    actionLabel: 'Open Triggers',
    path: PATHS.TRIGGERS,
  },
];

const withSetupSource = (path: string) => `${path}?from=setup`;

interface FirstRunOnboardingProps {
  onNavigate: (path: string) => void;
}

export const FirstRunOnboarding = ({ onNavigate }: FirstRunOnboardingProps) => (
  <section className="wf-app-card overflow-hidden">
    <div className="grid gap-0 lg:grid-cols-[minmax(0,0.95fr)_minmax(0,1.35fr)]">
      <div className="border-b border-slate-200 p-6 sm:p-8 lg:border-b-0 lg:border-r">
        <div className="wf-empty-icon">
          <Workflow size={24} />
        </div>
        <h2 className="text-2xl font-bold text-slate-900">Set up your first automation</h2>
        <p className="mt-3 max-w-md text-sm leading-6 text-slate-500">
          Start by defining the resources a service needs, then run it manually before adding scheduled or event-driven triggers.
        </p>
        <div className="mt-6 flex flex-wrap gap-3">
          <Button icon={Settings} onClick={() => onNavigate(withSetupSource(PATHS.CONFIGURATIONS_NEW))}>
            Create Service
          </Button>
          <Button variant="secondary" icon={BookOpen} onClick={() => onNavigate(withSetupSource(PATHS.APP_DOCS))}>
            Open Docs
          </Button>
          <Button variant="secondary" icon={Bot} onClick={() => onNavigate(withSetupSource(PATHS.AI_ASSISTANT))}>
            Ask AI Assistant
          </Button>
        </div>
      </div>

      <div className="divide-y divide-slate-200">
        {onboardingSteps.map(({ title, description, icon: Icon, actionLabel, path }, index) => (
          <button
            key={path}
            type="button"
            onClick={() => onNavigate(withSetupSource(path))}
            className="group flex w-full items-start gap-4 p-5 text-left transition-colors hover:bg-slate-50 sm:p-6"
          >
            <span className="flex h-10 w-10 flex-none items-center justify-center rounded-lg border border-slate-200 bg-slate-50 text-slate-700 group-hover:text-[var(--wf-app-text)]">
              <Icon size={18} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="flex items-center gap-2 text-sm font-semibold text-slate-900">
                <span className="text-xs font-bold text-slate-400">{index + 1}</span>
                {title}
              </span>
              <span className="mt-1 block text-sm leading-5 text-slate-500">{description}</span>
            </span>
            <span className="hidden flex-none items-center gap-2 text-sm font-semibold text-[var(--wf-accent)] sm:inline-flex">
              {actionLabel}
              <ArrowRight size={14} className="transition-transform group-hover:translate-x-0.5" />
            </span>
          </button>
        ))}
      </div>
    </div>
  </section>
);
