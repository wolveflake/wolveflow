import { createContext } from 'react';

/**
 * The node in Layout's sticky top bar that pages portal their header into.
 * Null when a page renders outside Layout (public/marketing routes), which
 * makes PageHeader fall back to rendering in place.
 *
 * Kept apart from PageHeader.tsx so that file exports only components and
 * fast refresh keeps working.
 */
export const PageHeaderSlotContext = createContext<HTMLElement | null>(null);
