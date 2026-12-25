import ReactJson from '@microlink/react-json-view';
import { useTheme } from '../../contexts/ThemeContext';
import type { WorkflowState } from '../../types';

interface StateInspectorProps {
  workflow: WorkflowState | null;
  loading?: boolean;
}

export const StateInspector = ({ workflow, loading }: StateInspectorProps) => {
  const { resolvedTheme } = useTheme();

  if (loading) {
    return (
      <div className="flex items-center justify-center p-8">
        <div className="text-gray-600">Loading state...</div>
      </div>
    );
  }

  if (!workflow) {
    return (
      <div className="flex items-center justify-center p-8">
        <div className="text-gray-500">No service state available</div>
      </div>
    );
  }

  return (
    <div className="bg-gray-50 rounded-lg border border-gray-200 p-4">
      <div className="mb-4">
        <h3 className="text-lg font-medium text-gray-900">Service State</h3>
        <p className="text-sm text-gray-500">Live state updates via Server-Sent Events</p>
      </div>

      <div className="bg-white rounded-md p-4 overflow-auto max-h-96">
        <ReactJson
          src={workflow}
          theme={resolvedTheme === 'dark' ? 'monokai' : 'rjv-default'}
          collapsed={1}
          displayDataTypes={false}
          displayObjectSize={true}
          enableClipboard={true}
          name="workflow"
          iconStyle="circle"
        />
      </div>

      <div className="mt-4 text-xs text-gray-500">
        Last updated: {workflow.mtime ? new Date(workflow.mtime * 1000).toLocaleString() : 'N/A'}
      </div>
    </div>
  );
};

export default StateInspector;
