import { useCallback } from 'react';
import { useAppSelector } from './useAppSelector';
import { useAppDispatch } from './useAppDispatch';
import {
  fetchProcessors as fetchProcessorsThunk,
  getProcessor as getProcessorThunk,
  createProcessor as createProcessorThunk,
  updateProcessor as updateProcessorThunk,
  deleteProcessor as deleteProcessorThunk,
  clearProcessorError,
} from '../store';
import type { Processor } from '../types/processor';

export const useProcessors = () => {
  const dispatch = useAppDispatch();
  const processors = useAppSelector((state) => state.processors);

  const fetchAll = useCallback(async () => {
    const result = await dispatch(fetchProcessorsThunk());
    return result.meta.requestStatus === 'fulfilled';
  }, [dispatch]);

  const handleGet = useCallback(
    async (processorId: string) => {
      const result = await dispatch(getProcessorThunk(processorId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleCreate = useCallback(
    async (processor: Processor) => {
      const result = await dispatch(createProcessorThunk(processor));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload as Processor;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleUpdate = useCallback(
    async (processor: Processor) => {
      const result = await dispatch(updateProcessorThunk(processor));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload as Processor;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleDelete = useCallback(
    async (processorId: string) => {
      const result = await dispatch(deleteProcessorThunk(processorId));
      if (result.meta.requestStatus === 'fulfilled') {
        return true;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const clearError = useCallback(() => {
    dispatch(clearProcessorError());
  }, [dispatch]);

  return {
    processors: processors.processors,
    currentProcessor: processors.currentProcessor,
    loading: processors.loading,
    error: processors.error,
    fetchProcessors: fetchAll,
    getProcessor: handleGet,
    createProcessor: handleCreate,
    updateProcessor: handleUpdate,
    deleteProcessor: handleDelete,
    clearError,
  };
};
