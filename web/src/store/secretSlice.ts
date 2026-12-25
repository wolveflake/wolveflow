import { createSlice, createAsyncThunk } from '@reduxjs/toolkit';
import type { PayloadAction } from '@reduxjs/toolkit';
import { secretsAPI } from '../api/secrets';
import type { SecretInfo } from '../types/trigger';

interface SecretsState {
  secrets: SecretInfo[];
  loading: boolean;
  error: string | null;
}

const initialState: SecretsState = {
  secrets: [],
  loading: false,
  error: null,
};

export const fetchSecrets = createAsyncThunk(
  'secrets/fetchAll',
  async (_, { rejectWithValue }) => {
    try {
      const response = await secretsAPI.list();
      return response.secrets || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch secrets');
    }
  }
);

export const createSecret = createAsyncThunk(
  'secrets/create',
  async (req: { name: string; key: string; value: string }, { rejectWithValue }) => {
    try {
      await secretsAPI.create(req);
      // Re-fetch the list to get the updated secret info
      const response = await secretsAPI.list();
      return response.secrets || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to create secret');
    }
  }
);

export const deleteSecret = createAsyncThunk(
  'secrets/delete',
  async (name: string, { rejectWithValue }) => {
    try {
      await secretsAPI.delete(name);
      return name;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to delete secret');
    }
  }
);

export const deleteSecretKey = createAsyncThunk(
  'secrets/deleteKey',
  async ({ name, key }: { name: string; key: string }, { rejectWithValue }) => {
    try {
      await secretsAPI.deleteKey(name, key);
      const response = await secretsAPI.list();
      return response.secrets || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to delete secret key');
    }
  }
);

export const updateSecretKey = createAsyncThunk(
  'secrets/updateKey',
  async (req: { name: string; key: string; value: string }, { rejectWithValue }) => {
    try {
      await secretsAPI.updateKey(req);
      const response = await secretsAPI.list();
      return response.secrets || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to update secret');
    }
  }
);

const secretSlice = createSlice({
  name: 'secrets',
  initialState,
  reducers: {
    clearSecretError: (state) => {
      state.error = null;
    },
  },
  extraReducers: (builder) => {
    builder.addCase(fetchSecrets.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(fetchSecrets.fulfilled, (state, action: PayloadAction<SecretInfo[]>) => {
      state.loading = false;
      state.secrets = action.payload;
    });
    builder.addCase(fetchSecrets.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    builder.addCase(createSecret.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(createSecret.fulfilled, (state, action: PayloadAction<SecretInfo[]>) => {
      state.loading = false;
      state.secrets = action.payload;
    });
    builder.addCase(createSecret.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    builder.addCase(deleteSecret.fulfilled, (state, action: PayloadAction<string>) => {
      state.secrets = state.secrets.filter((s) => s.name !== action.payload);
    });
    builder.addCase(deleteSecret.rejected, (state, action) => {
      state.error = action.payload as string;
    });

    builder.addCase(deleteSecretKey.fulfilled, (state, action: PayloadAction<SecretInfo[]>) => {
      state.secrets = action.payload;
    });
    builder.addCase(deleteSecretKey.rejected, (state, action) => {
      state.error = action.payload as string;
    });

    builder.addCase(updateSecretKey.fulfilled, (state, action: PayloadAction<SecretInfo[]>) => {
      state.secrets = action.payload;
    });
    builder.addCase(updateSecretKey.rejected, (state, action) => {
      state.error = action.payload as string;
    });
  },
});

export const { clearSecretError } = secretSlice.actions;
export default secretSlice.reducer;
