import { useCallback } from 'react';
import { useAppSelector } from './useAppSelector';
import { useAppDispatch } from './useAppDispatch';
import {
  triggerWorkflow,
  fetchWorkflows as fetchWorkflowsThunk,
  fetchMoreWorkflows as fetchMoreWorkflowsThunk,
  fetchWorkflowState,
  cancelWorkflow as cancelWorkflowThunk,
  retryWorkflow as retryWorkflowThunk,
  clearWorkflowError,
} from '../store';
import type { TriggerWorkflowRequest } from '../types';

export const useWorkflows = () => {
  const dispatch = useAppDispatch();
  const workflows = useAppSelector((state) => state.workflows);

  const handleTrigger = useCallback(
    async (request: TriggerWorkflowRequest) => {
      const result = await dispatch(triggerWorkflow(request));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const fetchAll = useCallback(async () => {
    const result = await dispatch(fetchWorkflowsThunk());
    return result.meta.requestStatus === 'fulfilled';
  }, [dispatch]);

  const fetchState = useCallback(
    async (workflowId: string) => {
      const result = await dispatch(fetchWorkflowState(workflowId));
      return result.meta.requestStatus === 'fulfilled';
    },
    [dispatch]
  );

  const handleCancel = useCallback(
    async (workflowId: string) => {
      const result = await dispatch(cancelWorkflowThunk(workflowId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleRetry = useCallback(
    async (workflowId: string) => {
      const result = await dispatch(retryWorkflowThunk(workflowId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload as string;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const loadMore = useCallback(async () => {
    if (!workflows.nextPageToken) return;
    await dispatch(fetchMoreWorkflowsThunk({ pageToken: workflows.nextPageToken }));
  }, [dispatch, workflows.nextPageToken]);

  const clearError = useCallback(() => {
    dispatch(clearWorkflowError());
  }, [dispatch]);

  return {
    workflows: workflows.workflows,
    currentWorkflow: workflows.currentWorkflow,
    loading: workflows.loading,
    loadingMore: workflows.loadingMore,
    hasMore: !!workflows.nextPageToken,
    error: workflows.error,
    triggerWorkflow: handleTrigger,
    fetchWorkflows: fetchAll,
    fetchWorkflowState: fetchState,
    cancelWorkflow: handleCancel,
    retryWorkflow: handleRetry,
    loadMore,
    clearError,
  };
};
