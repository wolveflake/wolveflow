import { useState, useCallback, useMemo } from 'react';
import { Plus, X, Check, AlertTriangle, ChevronDown } from 'lucide-react';
import type { FieldSchema } from '../../types/processor';

interface SourceStep {
  name: string;
  outputSchema?: Record<string, FieldSchema>;
}

interface InputMappingBuilderProps {
  mappings: Record<string, string>;
  onChange: (mappings: Record<string, string>) => void;
  inputSchema?: Record<string, FieldSchema>;
  sourceSteps: SourceStep[];
}

interface MappingRow {
  destination: string;
  source: string;
}

const mappingFieldClass =
  'w-full min-w-0 px-1.5 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none';
const mappingSelectClass =
  'w-full min-w-0 appearance-none pl-1.5 pr-5 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none';

function parseMappings(mappings: Record<string, string>): MappingRow[] {
  const rows = Object.entries(mappings).map(([dest, src]) => ({ destination: dest, source: src }));
  return rows.length > 0 ? rows : [];
}

function rowsToMappings(rows: MappingRow[]): Record<string, string> {
  const result: Record<string, string> = {};
  for (const row of rows) {
    const dest = row.destination.trim();
    if (dest && row.source.trim()) {
      result[dest] = row.source.trim();
    }
  }
  return result;
}

/** Parse "step_name.field" into parts */
function parseSource(source: string): { stepName: string; field: string } | null {
  const dot = source.indexOf('.');
  if (dot === -1) return null;
  return { stepName: source.substring(0, dot), field: source.substring(dot + 1) };
}

function TypeIndicator({ destType, sourceType }: { destType?: string; sourceType?: string }) {
  if (!destType || !sourceType) return null;
  const match = destType === sourceType;
  return match ? (
    <Check size={12} className="text-green-500" />
  ) : (
    <span title={`Type mismatch: expected ${destType}, got ${sourceType}`}>
      <AlertTriangle size={12} className="text-amber-500" />
    </span>
  );
}

export const InputMappingBuilder = ({ mappings, onChange, inputSchema, sourceSteps }: InputMappingBuilderProps) => {
  const initialRows = useMemo(() => {
    const existing = parseMappings(mappings);
    // Pre-populate required fields from input schema that aren't already mapped
    if (inputSchema) {
      const existingDests = new Set(existing.map((r) => r.destination));
      for (const [name, field] of Object.entries(inputSchema)) {
        if (field.required && !existingDests.has(name)) {
          existing.push({ destination: name, source: '' });
        }
      }
    }
    return existing;
  }, [mappings, inputSchema]);

  const [rows, setRows] = useState<MappingRow[]>(initialRows);

  const destFields = useMemo(() => {
    if (!inputSchema) return [];
    return Object.entries(inputSchema).map(([name, field]) => ({ name, ...field }));
  }, [inputSchema]);

  const sourceOptions = useMemo(() => {
    const options: { label: string; value: string; type?: string }[] = [];
    for (const step of sourceSteps) {
      if (step.outputSchema) {
        for (const [field, schema] of Object.entries(step.outputSchema)) {
          options.push({ label: `${step.name}.${field}`, value: `${step.name}.${field}`, type: schema.type });
        }
      }
    }
    return options;
  }, [sourceSteps]);

  const commitRows = useCallback(
    (updated: MappingRow[]) => {
      setRows(updated);
      onChange(rowsToMappings(updated));
    },
    [onChange]
  );

  const addRow = useCallback(() => {
    commitRows([...rows, { destination: '', source: '' }]);
  }, [rows, commitRows]);

  const removeRow = useCallback(
    (index: number) => {
      commitRows(rows.filter((_, i) => i !== index));
    },
    [rows, commitRows]
  );

  const updateRow = useCallback(
    (index: number, field: 'destination' | 'source', value: string) => {
      commitRows(rows.map((row, i) => (i === index ? { ...row, [field]: value } : row)));
    },
    [rows, commitRows]
  );

  const getDestType = (dest: string) => inputSchema?.[dest]?.type;
  const getSourceType = (source: string) => {
    const parsed = parseSource(source);
    if (!parsed) return undefined;
    const step = sourceSteps.find((s) => s.name === parsed.stepName);
    return step?.outputSchema?.[parsed.field]?.type;
  };

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between">
        <h3 className="text-xs font-semibold text-slate-700">Input Mappings</h3>
        <button
          type="button"
          onClick={addRow}
          className="flex items-center space-x-1 text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
        >
          <Plus size={12} />
          <span>Add Mapping</span>
        </button>
      </div>

      {rows.length === 0 ? (
        <p className="text-[10px] text-slate-400 italic">No input mappings defined</p>
      ) : (
        <div className="space-y-2">
          <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_14px_20px] gap-1 text-[10px] font-semibold text-slate-500 uppercase tracking-wider px-1">
            <span>Destination</span>
            <span>Source (step.field)</span>
            <span />
            <span />
          </div>
          {rows.map((row, index) => (
            <div key={index} className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_14px_20px] gap-1 items-center">
              {/* Destination: dropdown if schema available, else text */}
              {destFields.length > 0 ? (
                <div className="relative min-w-0">
                  <select
                    value={row.destination}
                    title={row.destination}
                    onChange={(e) => updateRow(index, 'destination', e.target.value)}
                    className={mappingSelectClass}
                  >
                    <option value="">Select field...</option>
                    {destFields.map((f) => (
                      <option key={f.name} value={f.name}>
                        {f.name} ({f.type}){f.required ? ' *' : ''}
                      </option>
                    ))}
                    {row.destination && !destFields.some((f) => f.name === row.destination) && (
                      <option value={row.destination}>{row.destination} </option>
                    )}
                  </select>
                  <ChevronDown
                    size={12}
                    className="pointer-events-none absolute right-1 top-1/2 -translate-y-1/2 text-slate-500"
                    aria-hidden="true"
                  />
                </div>
              ) : (
                <input
                  type="text"
                  value={row.destination}
                  title={row.destination}
                  onChange={(e) => updateRow(index, 'destination', e.target.value)}
                  placeholder="destination_field"
                  className={mappingFieldClass}
                />
              )}

              {/* Source: dropdown if source schemas available, else text */}
              {sourceOptions.length > 0 ? (
                <div className="relative min-w-0">
                  <select
                    value={row.source}
                    title={row.source}
                    onChange={(e) => updateRow(index, 'source', e.target.value)}
                    className={mappingSelectClass}
                  >
                    <option value="">Select source...</option>
                    {sourceOptions.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label} ({opt.type})
                      </option>
                    ))}
                    {row.source && !sourceOptions.some((opt) => opt.value === row.source) && (
                      <option value={row.source}>{row.source} </option>
                    )}
                  </select>
                  <ChevronDown
                    size={12}
                    className="pointer-events-none absolute right-1 top-1/2 -translate-y-1/2 text-slate-500"
                    aria-hidden="true"
                  />
                </div>
              ) : (
                <input
                  type="text"
                  value={row.source}
                  title={row.source}
                  onChange={(e) => updateRow(index, 'source', e.target.value)}
                  placeholder="step_name.field"
                  className={mappingFieldClass}
                />
              )}

              <TypeIndicator destType={getDestType(row.destination)} sourceType={getSourceType(row.source)} />

              <button
                type="button"
                onClick={() => removeRow(index)}
                className="p-0.5 text-slate-400 hover:text-red-600 rounded transition-colors justify-self-center"
              >
                <X size={12} />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};

export default InputMappingBuilder;
