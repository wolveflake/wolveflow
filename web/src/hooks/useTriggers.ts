import { useCallback } from 'react';
import { useAppSelector } from './useAppSelector';
import { useAppDispatch } from './useAppDispatch';
import {
  fetchTriggers as fetchTriggersThunk,
  getTrigger as getTriggerThunk,
  createTrigger as createTriggerThunk,
  updateTrigger as updateTriggerThunk,
  deleteTrigger as deleteTriggerThunk,
  enableTrigger as enableTriggerThunk,
  disableTrigger as disableTriggerThunk,
  fetchExecutions as fetchExecutionsThunk,
  manualTrigger as manualTriggerThunk,
  clearTriggerError,
} from '../store';
import type { Trigger } from '../types/trigger';

export const useTriggers = () => {
  const dispatch = useAppDispatch();
  const triggers = useAppSelector((state) => state.triggers);

  const fetchAll = useCallback(async () => {
    const result = await dispatch(fetchTriggersThunk());
    return result.meta.requestStatus === 'fulfilled';
  }, [dispatch]);

  const handleGet = useCallback(
    async (triggerId: string) => {
      const result = await dispatch(getTriggerThunk(triggerId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleCreate = useCallback(
    async (trigger: Partial<Trigger>) => {
      const result = await dispatch(createTriggerThunk(trigger));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload as Trigger;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleUpdate = useCallback(
    async (trigger: Partial<Trigger>) => {
      const result = await dispatch(updateTriggerThunk(trigger));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload as Trigger;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleDelete = useCallback(
    async (triggerId: string) => {
      const result = await dispatch(deleteTriggerThunk(triggerId));
      if (result.meta.requestStatus === 'fulfilled') {
        return true;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleEnable = useCallback(
    async (triggerId: string) => {
      const result = await dispatch(enableTriggerThunk(triggerId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleDisable = useCallback(
    async (triggerId: string) => {
      const result = await dispatch(disableTriggerThunk(triggerId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleFetchExecutions = useCallback(
    async (triggerId: string) => {
      const result = await dispatch(fetchExecutionsThunk(triggerId));
      return result.meta.requestStatus === 'fulfilled';
    },
    [dispatch]
  );

  const handleManualTrigger = useCallback(
    async (triggerId: string) => {
      const result = await dispatch(manualTriggerThunk(triggerId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload as string;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const clearError = useCallback(() => {
    dispatch(clearTriggerError());
  }, [dispatch]);

  return {
    triggers: triggers.triggers,
    currentTrigger: triggers.currentTrigger,
    runtimeInfo: triggers.runtimeInfo,
    executions: triggers.executions,
    loading: triggers.loading,
    error: triggers.error,
    fetchTriggers: fetchAll,
    getTrigger: handleGet,
    createTrigger: handleCreate,
    updateTrigger: handleUpdate,
    deleteTrigger: handleDelete,
    enableTrigger: handleEnable,
    disableTrigger: handleDisable,
    fetchExecutions: handleFetchExecutions,
    manualTrigger: handleManualTrigger,
    clearError,
  };
};
