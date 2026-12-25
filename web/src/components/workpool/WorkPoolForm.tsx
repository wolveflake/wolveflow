import { useState } from 'react';
import type { FormEvent } from 'react';
import Editor from '@monaco-editor/react';
import { useTheme } from '../../contexts/ThemeContext';
import { validateWorkPoolConfig, parseJobParams, type WorkPoolConfig } from '../../utils/workPoolUtils';

const defaultJobParams = `{
  "batch_size": 100
}`;

interface WorkPoolFormProps {
  onSubmit: (config: WorkPoolConfig) => Promise<void>;
  loading: boolean;
}

export const WorkPoolForm = ({ onSubmit, loading }: WorkPoolFormProps) => {
  const { resolvedTheme } = useTheme();
  const [numberOfShards, setNumberOfShards] = useState<number>(10);
  const [taskUrl, setTaskUrl] = useState<string>('http://localhost:8000/process');
  const [jobParamsJson, setJobParamsJson] = useState<string>(defaultJobParams);
  const [errors, setErrors] = useState<string[]>([]);

  const handleEditorChange = (value: string | undefined) => {
    setJobParamsJson(value || '{}');
    setErrors([]);
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();

    // Parse job params
    const jobParams = parseJobParams(jobParamsJson);
    if (jobParams === null) {
      setErrors(['Invalid JSON in Job Parameters']);
      return;
    }

    const config: WorkPoolConfig = {
      numberOfShards,
      taskUrl,
      jobParams,
    };

    // Validate config
    const validation = validateWorkPoolConfig(config);
    if (!validation.valid) {
      setErrors(validation.errors);
      return;
    }

    setErrors([]);
    await onSubmit(config);
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <label htmlFor="numberOfShards" className="block text-xs font-medium text-slate-700 mb-1">
            Number of Shards
          </label>
          <input
            type="number"
            id="numberOfShards"
            min={1}
            max={1000}
            value={numberOfShards}
            onChange={(e) => {
              setNumberOfShards(parseInt(e.target.value, 10) || 1);
              setErrors([]);
            }}
            className="w-full px-3 py-2 text-xs border border-slate-300 rounded-md shadow-sm focus:outline-none focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)]"
            placeholder="10"
          />
          <p className="mt-1 text-xs text-slate-500">Between 1 and 1000</p>
        </div>

        <div>
          <label htmlFor="taskUrl" className="block text-xs font-medium text-slate-700 mb-1">
            Task URL
          </label>
          <input
            type="text"
            id="taskUrl"
            value={taskUrl}
            onChange={(e) => {
              setTaskUrl(e.target.value);
              setErrors([]);
            }}
            className="w-full px-3 py-2 text-xs border border-slate-300 rounded-md shadow-sm focus:outline-none focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)]"
            placeholder="http://localhost:8000/process"
          />
          <p className="mt-1 text-xs text-slate-500">The endpoint each shard will call</p>
        </div>
      </div>

      <div>
        <label className="block text-xs font-medium text-slate-700 mb-1">
          Job Parameters (JSON)
        </label>
        <div className="border border-slate-300 rounded-md overflow-hidden">
          <Editor
            height="150px"
            defaultLanguage="json"
            value={jobParamsJson}
            onChange={handleEditorChange}
            options={{
              minimap: { enabled: false },
              fontSize: 12,
              lineNumbers: 'on',
              scrollBeyondLastLine: false,
              automaticLayout: true,
              tabSize: 2,
            }}
            theme={resolvedTheme === 'dark' ? 'vs-dark' : 'vs-light'}
          />
        </div>
        <p className="mt-1 text-xs text-slate-500">
          Parameters passed to all shards. Each shard receives{' '}
          <code className="bg-slate-100 px-1 rounded">{'{'} shard_index, total_shards, job_params {'}'}</code>
        </p>
      </div>

      {errors.length > 0 && (
        <div className="bg-red-50 border border-red-200 rounded-md p-3">
          <ul className="list-disc list-inside text-xs text-red-600 space-y-1">
            {errors.map((error, index) => (
              <li key={index}>{error}</li>
            ))}
          </ul>
        </div>
      )}

      <button
        type="submit"
        disabled={loading}
        className="w-full px-4 py-2 border border-transparent rounded-md shadow-sm text-xs font-medium text-white bg-gradient-to-r from-[var(--wf-primary-bg)] to-[var(--wf-accent-strong)] hover:from-[var(--wf-primary-bg-hover)] hover:to-[var(--wf-accent-strong)] disabled:opacity-50 disabled:cursor-not-allowed transition-all duration-200"
      >
        {loading ? 'Triggering...' : 'Trigger Work Pool'}
      </button>
    </form>
  );
};

export default WorkPoolForm;
