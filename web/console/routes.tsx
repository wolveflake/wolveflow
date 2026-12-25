import { createBrowserRouter, Navigate, Outlet } from 'react-router-dom';
import { Layout } from '../src/components/common/Layout';
import { PATHS } from '../src/routes/paths';
// Pages are imported one by one, not from src/pages/index.ts, so the
// console bundle holds only these.
import { DashboardPage } from '../src/pages/DashboardPage';
import { TriggerWorkflowPage } from '../src/pages/TriggerWorkflowPage';
import { WorkflowDetailPage } from '../src/pages/WorkflowDetailPage';
import { ConfigurationsPage } from '../src/pages/ConfigurationsPage';
import { ConfigurationEditorPage } from '../src/pages/ConfigurationEditorPage';
import { TriggersPage } from '../src/pages/TriggersPage';
import { CreateTriggerPage } from '../src/pages/CreateTriggerPage';
import { TriggerDetailPage } from '../src/pages/TriggerDetailPage';
import { SecretsPage } from '../src/pages/SecretsPage';
import { ProcessorsPage } from '../src/pages/ProcessorsPage';
import { CreateProcessorPage } from '../src/pages/CreateProcessorPage';
import { ProcessorDetailPage } from '../src/pages/ProcessorDetailPage';
import { DocsPage } from '../src/pages/DocsPage';

// The console's routes are the hosted app's /app routes that the local
// runtime serves. Anything else opens the runs list.
export const router = createBrowserRouter([
  {
    path: PATHS.APP,
    element: (
      <Layout>
        <Outlet />
      </Layout>
    ),
    children: [
      { index: true, element: <DashboardPage /> },
      { path: 'trigger', element: <TriggerWorkflowPage /> },
      { path: 'workflows/:workflowId', element: <WorkflowDetailPage /> },
      { path: 'configurations', element: <ConfigurationsPage /> },
      { path: 'configurations/:configId', element: <ConfigurationEditorPage /> },
      { path: 'triggers', element: <TriggersPage /> },
      { path: 'triggers/new', element: <CreateTriggerPage /> },
      { path: 'triggers/:triggerId', element: <TriggerDetailPage /> },
      { path: 'triggers/:triggerId/edit', element: <CreateTriggerPage /> },
      { path: 'secrets', element: <SecretsPage /> },
      { path: 'processors', element: <ProcessorsPage /> },
      { path: 'processors/new', element: <CreateProcessorPage /> },
      { path: 'processors/:processorId/edit', element: <CreateProcessorPage /> },
      { path: 'processors/:processorId', element: <ProcessorDetailPage /> },
      { path: 'docs', element: <DocsPage /> },
    ],
  },
  { path: '*', element: <Navigate to={PATHS.APP} replace /> },
]);
