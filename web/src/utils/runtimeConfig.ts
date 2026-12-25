// Runtime configuration the server injects as window.__WOLVEFLOW_RUNTIME_CONFIG__
// (see /runtime-config.js). This module reads only what the local console
// also uses; the hosted app's sign-in and analytics settings are read in
// hostedRuntimeConfig.ts.
export type RuntimeConfig = {
  // Set by the single-process local runtime: no sign-in, no analytics, and
  // only the pages that runtime serves.
  localMode?: boolean;
  [key: string]: unknown;
};

declare global {
  interface Window {
    __WOLVEFLOW_RUNTIME_CONFIG__?: RuntimeConfig;
  }
}

export const isLocalMode = (): boolean => window.__WOLVEFLOW_RUNTIME_CONFIG__?.localMode === true;
