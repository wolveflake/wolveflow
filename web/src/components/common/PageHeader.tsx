import { useContext, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { PageHeaderSlotContext } from './pageHeaderSlot';

/**
 * A page's identity and primary actions, rendered into Layout's sticky top bar.
 *
 * Pages used to render that block themselves, at the top of the scrolling body:
 * on a long service the Save button scrolled out of reach while the pinned bar
 * above it carried nothing but the theme toggle and the avatar. Portalling into
 * the bar keeps title and actions on screen for the whole page.
 */

interface PageHeaderProps {
  title: ReactNode;
  /** One line of context under the title. Hidden on narrow screens. */
  subtitle?: ReactNode;
  /** Leading control, typically a back button. */
  back?: ReactNode;
  /** Primary actions, right-aligned before the account controls. */
  actions?: ReactNode;
}

export const PageHeader = ({
  title,
  subtitle,
  back,
  actions,
}: PageHeaderProps) => {
  const slot = useContext(PageHeaderSlotContext);

  const content = (
    <>
      {back}
      <div className="min-w-0">
        <h1 className="truncate text-base font-semibold leading-tight text-slate-900">
          {title}
        </h1>
        {subtitle && (
          <p className="hidden truncate text-xs text-slate-500 sm:block">
            {subtitle}
          </p>
        )}
      </div>
      {actions && (
        <div className="ml-auto flex shrink-0 items-center gap-2">{actions}</div>
      )}
    </>
  );

  // No slot means the page renders outside Layout (public/marketing routes);
  // fall back to rendering the header in place.
  if (!slot) {
    return <div className="flex min-w-0 items-center gap-3">{content}</div>;
  }
  return createPortal(content, slot);
};
