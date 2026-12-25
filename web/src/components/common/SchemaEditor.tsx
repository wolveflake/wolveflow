import { useCallback } from 'react';
import { Plus, X } from 'lucide-react';
import type { FieldSchema } from '../../types/processor';

interface SchemaRow {
  name: string;
  type: string;
  required: boolean;
  description: string;
}

interface SchemaEditorProps {
  label: string;
  rows: SchemaRow[];
  onChange: (rows: SchemaRow[]) => void;
  error?: string;
  readOnly?: boolean;
}

const FIELD_TYPES = ['string', 'number', 'boolean', 'object', 'array', 'secret'];

export function schemaToRows(schema?: Record<string, FieldSchema>): SchemaRow[] {
  if (!schema) return [];
  return Object.entries(schema).map(([name, field]) => ({
    name,
    type: field.type || 'string',
    required: field.required ?? false,
    description: field.description || '',
  }));
}

export function rowsToSchema(rows: SchemaRow[]): Record<string, FieldSchema> {
  const schema: Record<string, FieldSchema> = {};
  for (const row of rows) {
    const name = row.name.trim();
    if (!name) continue;
    schema[name] = { type: row.type, required: row.required, description: row.description };
  }
  return schema;
}

export const SchemaEditor = ({ label, rows, onChange, error, readOnly }: SchemaEditorProps) => {
  const addRow = useCallback(() => {
    onChange([...rows, { name: '', type: 'string', required: false, description: '' }]);
  }, [rows, onChange]);

  const removeRow = useCallback(
    (index: number) => {
      onChange(rows.filter((_, i) => i !== index));
    },
    [rows, onChange]
  );

  const updateRow = useCallback(
    (index: number, field: keyof SchemaRow, value: string | boolean) => {
      onChange(rows.map((row, i) => (i === index ? { ...row, [field]: value } : row)));
    },
    [rows, onChange]
  );

  const readOnlyInputClass = 'bg-slate-50 text-slate-500 cursor-not-allowed';

  return (
    <div>
      <div className="flex items-center justify-between mb-2">
        <h2 className="text-sm font-semibold text-slate-900">{label}</h2>
        {!readOnly && (
          <button
            type="button"
            onClick={addRow}
            className="flex items-center space-x-1 text-[10px] text-[var(--wf-accent)] hover:text-[var(--wf-accent-strong)] font-medium"
          >
            <Plus size={12} />
            <span>Add Field</span>
          </button>
        )}
      </div>

      {rows.length === 0 ? (
        <p className="text-[10px] text-slate-400 italic">No fields defined</p>
      ) : (
        <div className="space-y-3">
          {rows.map((row, index) => (
            <div key={index} className="border border-slate-200 rounded-lg p-3 space-y-2">
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  value={row.name}
                  onChange={(e) => updateRow(index, 'name', e.target.value)}
                  placeholder="field_name"
                  readOnly={readOnly}
                  className={`flex-1 min-w-0 px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none ${readOnly ? readOnlyInputClass : ''}`}
                />
                <select
                  value={row.type}
                  onChange={(e) => updateRow(index, 'type', e.target.value)}
                  disabled={readOnly}
                  className={`w-24 shrink-0 px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none ${readOnly ? readOnlyInputClass : ''}`}
                >
                  {FIELD_TYPES.map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </select>
                <label className="flex items-center gap-1 shrink-0 text-[10px] text-slate-500">
                  <input
                    type="checkbox"
                    checked={row.required}
                    onChange={(e) => updateRow(index, 'required', e.target.checked)}
                    disabled={readOnly}
                    className={`rounded border-slate-300 text-[var(--wf-accent)] focus:ring-[var(--wf-accent)] ${readOnly ? 'cursor-not-allowed' : ''}`}
                  />
                  Req
                </label>
                {!readOnly && (
                  <button
                    type="button"
                    onClick={() => removeRow(index)}
                    className="p-1 shrink-0 text-slate-400 hover:text-red-600 rounded transition-colors"
                  >
                    <X size={14} />
                  </button>
                )}
              </div>
              <input
                type="text"
                value={row.description}
                onChange={(e) => updateRow(index, 'description', e.target.value)}
                placeholder="Description"
                readOnly={readOnly}
                className={`w-full px-2 py-1.5 text-xs border border-slate-300 rounded-lg focus:ring-2 focus:ring-[var(--wf-accent)] focus:border-[var(--wf-accent)] outline-none ${readOnly ? readOnlyInputClass : ''}`}
              />
            </div>
          ))}
        </div>
      )}

      {error && <p className="mt-1 text-[10px] text-red-500">{error}</p>}
    </div>
  );
};

export default SchemaEditor;
