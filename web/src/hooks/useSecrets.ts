import { useCallback } from 'react';
import { useAppSelector } from './useAppSelector';
import { useAppDispatch } from './useAppDispatch';
import {
  fetchSecrets as fetchSecretsThunk,
  createSecret as createSecretThunk,
  deleteSecret as deleteSecretThunk,
  deleteSecretKey as deleteSecretKeyThunk,
  updateSecretKey as updateSecretKeyThunk,
  clearSecretError,
} from '../store';

export const useSecrets = () => {
  const dispatch = useAppDispatch();
  const secrets = useAppSelector((state) => state.secrets);

  const fetchAll = useCallback(async () => {
    const result = await dispatch(fetchSecretsThunk());
    return result.meta.requestStatus === 'fulfilled';
  }, [dispatch]);

  const handleCreate = useCallback(
    async (req: { name: string; key: string; value: string }) => {
      const result = await dispatch(createSecretThunk(req));
      if (result.meta.requestStatus === 'fulfilled') {
        return true;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleDelete = useCallback(
    async (name: string) => {
      const result = await dispatch(deleteSecretThunk(name));
      if (result.meta.requestStatus === 'fulfilled') {
        return true;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleDeleteKey = useCallback(
    async (name: string, key: string) => {
      const result = await dispatch(deleteSecretKeyThunk({ name, key }));
      if (result.meta.requestStatus === 'fulfilled') {
        return true;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const handleUpdateKey = useCallback(
    async (req: { name: string; key: string; value: string }) => {
      const result = await dispatch(updateSecretKeyThunk(req));
      if (result.meta.requestStatus === 'fulfilled') {
        return true;
      }
      throw new Error(result.payload as string);
    },
    [dispatch]
  );

  const clearError = useCallback(() => {
    dispatch(clearSecretError());
  }, [dispatch]);

  return {
    secrets: secrets.secrets,
    loading: secrets.loading,
    error: secrets.error,
    fetchSecrets: fetchAll,
    createSecret: handleCreate,
    deleteSecret: handleDelete,
    deleteSecretKey: handleDeleteKey,
    updateSecretKey: handleUpdateKey,
    clearError,
  };
};
