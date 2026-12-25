import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link, useLocation } from 'react-router-dom';
import {
  LayoutDashboard,
  BarChart3,
  Workflow,
  Clock,
  Settings,
  Cpu,
  KeyRound,
  PanelLeftClose,
  PanelLeftOpen,
  BookOpen,
  Bot,
  Zap,
  ArrowLeft,
  Plug,
  Users,
  FolderTree,
} from 'lucide-react';
import { CLOUD_ONLY_APP_PATHS, PATHS } from '../../routes/paths';
import { isLocalMode } from '../../utils/runtimeConfig';
import { PageHeaderSlotContext } from './pageHeaderSlot';
import { ThemeToggle } from './ThemeToggle';
import './LayoutTheme.css';

interface LayoutProps {
  children: ReactNode;
  // Account controls come from the caller so this layout has no sign-in
  // dependency: the hosted app passes its organization switcher and user menu
  // (components/auth/HostedLayout), the local console passes nothing.
  orgSwitcher?: ReactNode;
  accountMenu?: (options: { showName: boolean }) => ReactNode;
}

type NavItem = {
  to: string;
  label: string;
  icon: React.ElementType;
  exact?: boolean;
  activePrefixes?: string[];
};

type NavSection = {
  title: string | null;
  items: NavItem[];
};

const allNavSections: NavSection[] = [
  // Runtime — the things you build with, in dependency order: processors are
  // composed into services, services are fired by triggers, and the assistant
  // authors all three.
  {
    title: 'Runtime',
    items: [
      { to: PATHS.PROCESSORS, label: 'Processors', icon: Cpu },
      { to: PATHS.CONFIGURATIONS, label: 'Services', icon: Settings },
      { to: PATHS.TRIGGERS, label: 'Triggers', icon: Clock },
      { to: PATHS.AI_ASSISTANT, label: 'AI Assistant', icon: Bot },
    ],
  },
  // Operations — watching and driving what is already built.
  {
    title: 'Operations',
    items: [
      {
        to: PATHS.APP,
        label: 'Runs',
        icon: LayoutDashboard,
        exact: true,
        activePrefixes: ['/app/workflows'],
      },
      { to: PATHS.TRIGGER_WORKFLOW, label: 'Run Service', icon: Zap },
      { to: PATHS.METRICS, label: 'Observability', icon: BarChart3 },
    ],
  },
  // Configuration — who may do what, and the credentials they do it with.
  {
    title: 'Configuration',
    items: [
      {
        to: PATHS.TEAMS,
        label: 'Teams',
        icon: Users,
        activePrefixes: ['/app/teams'],
      },
      { to: PATHS.DOMAINS, label: 'RPC Domain', icon: FolderTree },
      { to: PATHS.SECRETS, label: 'Secrets', icon: KeyRound },
      { to: PATHS.AGENT_ACCESS, label: 'Agent Access Control', icon: Plug },
    ],
  },
  {
    title: 'Help',
    items: [{ to: PATHS.APP_DOCS, label: 'Docs', icon: BookOpen }],
  },
];

// The local runtime serves only the core pages.
const navSections: NavSection[] = isLocalMode()
  ? allNavSections
      .map((section) => ({
        ...section,
        items: section.items.filter((item) => !CLOUD_ONLY_APP_PATHS.includes(item.to)),
      }))
      .filter((section) => section.items.length > 0)
  : allNavSections;

export const Layout = ({ children, orgSwitcher, accountMenu }: LayoutProps) => {
  const location = useLocation();
  const showSetupReturn = useMemo(
    () =>
      location.pathname !== PATHS.APP &&
      new URLSearchParams(location.search).get('from') === 'setup',
    [location.pathname, location.search]
  );
  const [isSidebarOpen, setSidebarOpen] = useState(false);
  const [showUserName, setShowUserName] = useState(() => {
    if (typeof window === 'undefined') {
      return true;
    }
    return window.matchMedia('(min-width: 640px)').matches;
  });

  useEffect(() => {
    if (typeof window === 'undefined') {
      return undefined;
    }

    const mediaQuery = window.matchMedia('(min-width: 640px)');
    const update = () => setShowUserName(mediaQuery.matches);
    update();

    mediaQuery.addEventListener('change', update);
    return () => mediaQuery.removeEventListener('change', update);
  }, []);

  // Callback ref rather than useRef: pages portal into this node, so the tree
  // has to re-render once it exists.
  const [headerSlot, setHeaderSlot] = useState<HTMLDivElement | null>(null);

  const closeSidebar = () => setSidebarOpen(false);
  const isActivePath = (
    to: string,
    exact?: boolean,
    activePrefixes: string[] = []
  ) => {
    if (
      activePrefixes.some(
        (prefix) =>
          location.pathname === prefix ||
          location.pathname.startsWith(`${prefix}/`)
      )
    ) {
      return true;
    }
    if (exact) {
      return location.pathname === to;
    }
    return location.pathname === to || location.pathname.startsWith(`${to}/`);
  };

  return (
    <div className="wf-app-theme flex min-h-screen w-full overflow-x-hidden bg-slate-50">
      {isSidebarOpen && (
        <button
          className="wf-app-overlay lg:hidden"
          aria-label="Close sidebar"
          onClick={closeSidebar}
        />
      )}

      {/* Sidebar */}
      <aside
        className={`wf-app-sidebar inset-y-0 left-0 z-40 w-64 border-r border-slate-200 lg:static lg:z-auto lg:block lg:w-56 ${
          isSidebarOpen ? 'fixed translate-x-0' : 'hidden lg:block'
        }`}
      >
        {/* Logo/Brand */}
        <div className="p-6 border-b border-slate-200">
          <div className="flex items-center space-x-2">
            <div className="wf-app-brand-icon w-8 h-8 rounded-lg flex items-center justify-center">
              <Workflow className="w-5 h-5 text-white" strokeWidth={2} />
            </div>
            <h1 className="wf-app-brand-name text-xl font-bold text-slate-900 tracking-tight">
              Wolveflake
            </h1>
          </div>
          <p className="text-xs text-slate-500 mt-1">
            Service Builder & Orchestration System
          </p>
        </div>

        {/* Organization Switcher */}
        {orgSwitcher && (
          <div className="p-4 border-b border-slate-200">{orgSwitcher}</div>
        )}

        {/* Navigation */}
        <nav className="p-4 space-y-5">
          {navSections.map(({ title, items }, sectionIdx) => (
            <div key={title ?? `section-${sectionIdx}`}>
              {title && (
                <div className="px-4 pb-2 text-[11px] font-semibold uppercase tracking-[0.18em] text-slate-400">
                  {title}
                </div>
              )}
              <div className="space-y-1">
                {items.map(
                  ({ to, label, icon: Icon, exact, activePrefixes }) => {
                    const isActive = isActivePath(to, exact, activePrefixes);

                    return (
                      <Link
                        key={to}
                        to={to}
                        onClick={closeSidebar}
                        className={`flex items-center space-x-3 px-4 py-2.5 rounded-r-lg transition-all duration-200 group ${
                          isActive
                            ? 'wf-app-nav-active'
                            : 'text-slate-700 hover:bg-white hover:text-slate-900 border-l-4 border-transparent'
                        }`}
                      >
                        <Icon
                          className={`w-5 h-5 ${isActive ? '' : 'text-slate-500 group-hover:text-slate-900'}`}
                          strokeWidth={2}
                        />
                        <span className="font-medium">{label}</span>
                      </Link>
                    );
                  }
                )}
              </div>
            </div>
          ))}
        </nav>
      </aside>

      {/* Main content */}
      <div className="flex-1 flex w-full min-w-0 flex-col">
        {/* Header */}
        <header className="wf-app-topbar bg-white border-b border-slate-200">
          <div className="flex min-h-13 w-full min-w-0 items-center gap-3 px-4 py-2 md:px-6 lg:px-8">
            <button
              onClick={() => setSidebarOpen((v) => !v)}
              className="inline-flex h-9 w-9 items-center justify-center rounded-md border border-slate-300 bg-white text-slate-700 hover:bg-slate-50 lg:hidden"
              aria-label={
                isSidebarOpen ? 'Close navigation' : 'Open navigation'
              }
            >
              {isSidebarOpen ? (
                <PanelLeftClose size={16} />
              ) : (
                <PanelLeftOpen size={16} />
              )}
            </button>
            {/* Pages portal their title and primary actions in here. */}
            <div
              ref={setHeaderSlot}
              className="flex min-w-0 flex-1 items-center gap-3"
            />
            <div className="ml-auto flex min-w-0 shrink-0 items-center justify-end gap-2 sm:gap-3">
              {showSetupReturn && (
                <Link
                  to={PATHS.APP}
                  className="inline-flex min-h-9 items-center gap-2 rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm font-semibold text-slate-700 transition-colors hover:bg-slate-50 hover:text-slate-900"
                >
                  <ArrowLeft size={14} />
                  <span className="hidden sm:inline">Back to setup</span>
                  <span className="sm:hidden">Setup</span>
                </Link>
              )}
              <ThemeToggle compact />
              {accountMenu?.({ showName: showUserName })}
            </div>
          </div>
        </header>

        {/* Page content */}
        <main className="wf-app-main flex-1 overflow-y-auto overflow-x-hidden bg-slate-50 p-4 md:p-6 lg:p-8 min-w-0">
          <PageHeaderSlotContext.Provider value={headerSlot}>
            {children}
          </PageHeaderSlotContext.Provider>
        </main>
      </div>
    </div>
  );
};
