// Entry point of the local console: the web UI that `wolveflow serve`
// embeds. It has the runtime pages only, with no sign-in, analytics or
// marketing site. The hosted app's entry point is src/main.tsx.
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { Provider } from 'react-redux';
import { RouterProvider } from 'react-router-dom';
import '@fontsource-variable/geist';
import '@fontsource-variable/geist-mono';
import { store } from '../src/store';
import { ThemeProvider } from '../src/contexts/ThemeContext';
import { ViewDensityProvider } from '../src/contexts/ViewDensityContext';
import { ErrorBoundary } from '../src/components/error/ErrorBoundary';
import '../src/index.css';
import { router } from './routes';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider>
      <Provider store={store}>
        <div className="wf-global-shell">
          <div className="wf-global-grid" aria-hidden />
          <div className="wf-global-content">
            <ErrorBoundary>
              <ViewDensityProvider>
                <RouterProvider router={router} />
              </ViewDensityProvider>
            </ErrorBoundary>
          </div>
        </div>
      </Provider>
    </ThemeProvider>
  </StrictMode>,
);
