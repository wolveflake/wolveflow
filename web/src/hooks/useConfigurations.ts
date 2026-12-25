import { useCallback } from 'react';
import { useAppSelector } from './useAppSelector';
import { useAppDispatch } from './useAppDispatch';
import {
  fetchConfigurations as fetchConfigurationsThunk,
  getConfiguration as getConfigurationThunk,
  saveConfiguration as saveConfigurationThunk,
  deleteConfiguration as deleteConfigurationThunk,
  clearConfigurationError,
} from '../store';
import type { WorkflowConfiguration } from '../types/configuration';

export const useConfigurations = () => {
  const dispatch = useAppDispatch();
  const configurations = useAppSelector((state) => state.configurations);

  const fetchAll = useCallback(async () => {
    const result = await dispatch(fetchConfigurationsThunk());
    return result.meta.requestStatus === 'fulfilled';
  }, [dispatch]);

  const handleGet = useCallback(
    async (configId: string) => {
      const result = await dispatch(getConfigurationThunk(configId));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleSave = useCallback(
    async (config: WorkflowConfiguration) => {
      const result = await dispatch(saveConfigurationThunk(config));
      if (result.meta.requestStatus === 'fulfilled') {
        return result.payload;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleDelete = useCallback(
    async (configId: string) => {
      const result = await dispatch(deleteConfigurationThunk(configId));
      if (result.meta.requestStatus === 'fulfilled') {
        return true;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const clearError = useCallback(() => {
    dispatch(clearConfigurationError());
  }, [dispatch]);

  return {
    configurations: configurations.configurations,
    currentConfiguration: configurations.currentConfiguration,
    loading: configurations.loading,
    error: configurations.error,
    fetchConfigurations: fetchAll,
    getConfiguration: handleGet,
    saveConfiguration: handleSave,
    deleteConfiguration: handleDelete,
    clearError,
  };
};
