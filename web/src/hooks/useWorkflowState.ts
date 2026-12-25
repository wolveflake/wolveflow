import { useEffect, useState, useCallback, useRef } from 'react';
import { useAppDispatch } from './useAppDispatch';
import { updateWorkflowState } from '../store';
import { SSEClient } from '../api';
import { getToken } from '../api/client';
import { configurationsAPI } from '../api/configurations';
import { workflowsAPI } from '../api/workflows';
import type { WorkflowState, StepInfo } from '../types';
import type { StepConfig } from '../types/configuration';

// Enrich workflow state steps with name and inputs from the workflow config.
// Also synthesizes pending placeholders for configured steps that haven't
// started executing yet, so the full DAG shape is visible while a run is
// in progress — otherwise the SSE stream only reports executed steps and
// downstream nodes (e.g. slack_reply after chatgpt_process) would be hidden.
function enrichWithConfig(state: WorkflowState, configSteps: StepConfig[] | null): WorkflowState {
  if (!configSteps) return state;

  const enrichedSteps: Record<number, StepInfo> = { ...(state.steps || {}) };
  for (const cfgStep of configSteps) {
    const step = enrichedSteps[cfgStep.id];
    if (step) {
      enrichedSteps[cfgStep.id] = {
        ...step,
        name: cfgStep.name || step.name,
        inputs: cfgStep.inputs?.length ? cfgStep.inputs : step.inputs,
      };
    } else {
      enrichedSteps[cfgStep.id] = {
        stepId: cfgStep.id,
        status: 'pending',
        mtime: 0,
        name: cfgStep.name,
        inputs: cfgStep.inputs || [],
        color: '#9CA3AF',
      };
    }
  }

  return { ...state, steps: enrichedSteps };
}

// Fold previously-fetched event payloads (by event ID) into a fresh state so
// a late-arriving SSE frame doesn't wipe them out. Preserves the fresh state's
// `name`, `status`, `inputs` (from config) and just overlays payload fields.
function applyCachedPayloads(
  state: WorkflowState,
  outputByEventId: Map<string, any>,
): WorkflowState {
  if (!state.steps) return state;
  const steps = state.steps;
  const enriched: Record<number, StepInfo> = { ...steps };

  for (const [stepIdStr, step] of Object.entries(steps)) {
    const stepId = Number(stepIdStr);
    const output = step.eventId ? outputByEventId.get(step.eventId) : undefined;

    const inputPayloads: Record<string, any> = {};
    if (step.inputs?.length) {
      for (const inputStepId of step.inputs) {
        const inputStep = steps[inputStepId];
        const inputOut = inputStep?.eventId ? outputByEventId.get(inputStep.eventId) : undefined;
        if (inputOut !== undefined) {
          const inputName = inputStep?.name || (inputStepId === 0 ? 'entry' : `step_${inputStepId}`);
          inputPayloads[inputName] = inputOut;
        }
      }
    }

    enriched[stepId] = {
      ...step,
      ...(output !== undefined && { outputPayload: output }),
      ...(Object.keys(inputPayloads).length > 0 && { inputPayloads }),
    };
  }
  return { ...state, steps: enriched };
}

export const useWorkflowState = (workflowId: string | null) => {
  const dispatch = useAppDispatch();
  const [state, setState] = useState<WorkflowState | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [sseClient] = useState(() => new SSEClient(getToken));
  const configStepsRef = useRef<StepConfig[] | null>(null);
  const fetchedCfgIdRef = useRef<string | null>(null);
  const latestStateRef = useRef<WorkflowState | null>(null);
  // Cache event payloads by eventId so late arrivals (config fetch, SSE
  // heartbeats) don't lose them when we re-enrich state.
  const payloadCacheRef = useRef<Map<string, any>>(new Map());
  const inFlightEventsRef = useRef<Set<string>>(new Set());

  // Merge the current raw SSE data with whatever we've cached (config + payloads)
  // and push to React + Redux. Idempotent and safe to call repeatedly.
  const applyAndSet = useCallback(() => {
    const latest = latestStateRef.current;
    if (!latest) return;
    const withConfig = enrichWithConfig(latest, configStepsRef.current);
    const withPayloads = applyCachedPayloads(withConfig, payloadCacheRef.current);
    setState(withPayloads);
    dispatch(updateWorkflowState(withPayloads));
  }, [dispatch]);

  // Kick off fetches for any step.eventId we haven't seen before. Each event
  // lands in payloadCacheRef; when any finish we re-apply state.
  const fetchMissingEvents = useCallback((data: WorkflowState) => {
    const steps = data.steps || {};
    for (const step of Object.values(steps)) {
      const eventId = step.eventId;
      if (!eventId) continue;
      if (payloadCacheRef.current.has(eventId)) continue;
      if (inFlightEventsRef.current.has(eventId)) continue;
      inFlightEventsRef.current.add(eventId);
      workflowsAPI
        .getEvent(eventId)
        .then((eventObj) => {
          payloadCacheRef.current.set(eventId, eventObj.event ?? eventObj);
          inFlightEventsRef.current.delete(eventId);
          applyAndSet();
        })
        .catch((err) => {
          inFlightEventsRef.current.delete(eventId);
          console.warn('[useWorkflowState] getEvent failed', { eventId, err });
        });
    }
  }, [applyAndSet]);

  const handleMessage = useCallback(
    (data: WorkflowState) => {
      latestStateRef.current = data;

      // Fetch config once per workflow_cfg_id. On success, re-apply state so
      // DAG inputs / step names appear as soon as it resolves.
      if (data.workflowCfgId && data.workflowCfgId !== fetchedCfgIdRef.current) {
        fetchedCfgIdRef.current = data.workflowCfgId;
        configurationsAPI
          .get(data.workflowCfgId)
          .then((resp) => {
            configStepsRef.current = resp.workflow_cfg.steps;
            applyAndSet();
          })
          .catch((err) => {
            console.warn('[useWorkflowState] config fetch failed:', err);
          });
      }

      applyAndSet();
      setLoading(false);
      fetchMissingEvents(data);
    },
    [applyAndSet, fetchMissingEvents]
  );

  const handleError = useCallback((event: Event) => {
    console.error('SSE error:', event);
    setError('Connection error');
    setLoading(false);
  }, []);

  useEffect(() => {
    if (!workflowId) {
      setLoading(false);
      return;
    }

    setLoading(true);
    setError(null);
    configStepsRef.current = null;
    fetchedCfgIdRef.current = null;
    latestStateRef.current = null;
    payloadCacheRef.current = new Map();
    inFlightEventsRef.current = new Set();

    const sseUrl = `/v1/workflow/state/${workflowId}/stream`;
    sseClient.connect(sseUrl, handleMessage, handleError);

    return () => {
      sseClient.disconnect();
    };
  }, [workflowId, sseClient, handleMessage, handleError]);

  const reconnect = useCallback(() => {
    if (workflowId) {
      sseClient.disconnect();
      setLoading(true);
      setError(null);
      const sseUrl = `/v1/workflow/state/${workflowId}/stream`;
      sseClient.connect(sseUrl, handleMessage, handleError);
    }
  }, [workflowId, sseClient, handleMessage, handleError]);

  return {
    state,
    loading,
    error,
    isConnected: sseClient.isConnected(),
    reconnect,
  };
};
