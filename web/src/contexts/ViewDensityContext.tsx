import { createContext, useContext, useState } from 'react';
import type { ReactNode } from 'react';

type ViewDensity = 'compact' | 'comfortable';

interface ViewDensityContextType {
  density: ViewDensity;
  setDensity: (density: ViewDensity) => void;
  toggleDensity: () => void;
}

const ViewDensityContext = createContext<ViewDensityContextType | undefined>(undefined);

export const ViewDensityProvider = ({ children }: { children: ReactNode }) => {
  const [density, setDensity] = useState<ViewDensity>('comfortable');

  const toggleDensity = () => {
    setDensity(prev => prev === 'compact' ? 'comfortable' : 'compact');
  };

  return (
    <ViewDensityContext.Provider value={{ density, setDensity, toggleDensity }}>
      {children}
    </ViewDensityContext.Provider>
  );
};

export const useViewDensity = () => {
  const context = useContext(ViewDensityContext);
  if (context === undefined) {
    throw new Error('useViewDensity must be used within a ViewDensityProvider');
  }
  return context;
};
