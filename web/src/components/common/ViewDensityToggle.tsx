import { LayoutGrid, List } from 'lucide-react';
import { useViewDensity } from '../../contexts/ViewDensityContext';

export const ViewDensityToggle = () => {
  const { density, toggleDensity } = useViewDensity();

  return (
    <button
      onClick={toggleDensity}
      className="inline-flex h-9 items-center space-x-2 rounded-md border border-slate-300 bg-white px-3 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-50"
      title={`Switch to ${density === 'compact' ? 'comfortable' : 'compact'} view`}
    >
      {density === 'compact' ? (
        <>
          <LayoutGrid size={14} />
          <span>Comfortable</span>
        </>
      ) : (
        <>
          <List size={14} />
          <span>Compact</span>
        </>
      )}
    </button>
  );
};
