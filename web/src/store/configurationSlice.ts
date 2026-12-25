import { createSlice, createAsyncThunk } from '@reduxjs/toolkit';
import type { PayloadAction } from '@reduxjs/toolkit';
import { configurationsAPI } from '../api/configurations';
import type { ConfigurationsState, WorkflowConfiguration } from '../types/configuration';

const initialState: ConfigurationsState = {
  configurations: [],
  currentConfiguration: null,
  loading: false,
  error: null,
};

export const fetchConfigurations = createAsyncThunk(
  'configurations/fetchAll',
  async (_, { rejectWithValue }) => {
    try {
      const response = await configurationsAPI.list();
      return response.config?.workflows || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch configurations');
    }
  }
);

export const getConfiguration = createAsyncThunk(
  'configurations/get',
  async (configId: string, { rejectWithValue }) => {
    try {
      const response = await configurationsAPI.get(configId);
      return response.workflow_cfg;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to get configuration');
    }
  }
);

export const deleteConfiguration = createAsyncThunk(
  'configurations/delete',
  async (configId: string, { rejectWithValue }) => {
    try {
      await configurationsAPI.delete(configId);
      return configId;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to delete configuration');
    }
  }
);

export const saveConfiguration = createAsyncThunk(
  'configurations/save',
  async (config: WorkflowConfiguration, { rejectWithValue }) => {
    try {
      await configurationsAPI.save(config);
      return config;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to save configuration');
    }
  }
);

const configurationSlice = createSlice({
  name: 'configurations',
  initialState,
  reducers: {
    clearConfigurationError: (state) => {
      state.error = null;
    },
    setCurrentConfiguration: (state, action: PayloadAction<WorkflowConfiguration | null>) => {
      state.currentConfiguration = action.payload;
    },
  },
  extraReducers: (builder) => {
    // Fetch all
    builder.addCase(fetchConfigurations.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(fetchConfigurations.fulfilled, (state, action: PayloadAction<WorkflowConfiguration[]>) => {
      state.loading = false;
      state.configurations = action.payload;
    });
    builder.addCase(fetchConfigurations.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Get single
    builder.addCase(getConfiguration.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(getConfiguration.fulfilled, (state, action: PayloadAction<WorkflowConfiguration>) => {
      state.loading = false;
      state.currentConfiguration = action.payload;
    });
    builder.addCase(getConfiguration.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Save
    builder.addCase(saveConfiguration.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(saveConfiguration.fulfilled, (state, action: PayloadAction<WorkflowConfiguration>) => {
      state.loading = false;
      const index = state.configurations.findIndex((c) => c.id === action.payload.id);
      if (index !== -1) {
        state.configurations[index] = action.payload;
      } else {
        state.configurations.push(action.payload);
      }
      state.currentConfiguration = action.payload;
    });
    builder.addCase(saveConfiguration.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Delete
    builder.addCase(deleteConfiguration.pending, (state) => {
      state.error = null;
    });
    builder.addCase(deleteConfiguration.fulfilled, (state, action: PayloadAction<string>) => {
      state.configurations = state.configurations.filter((c) => c.id !== action.payload);
    });
    builder.addCase(deleteConfiguration.rejected, (state, action) => {
      state.error = action.payload as string;
    });
  },
});

export const { clearConfigurationError, setCurrentConfiguration } = configurationSlice.actions;
export default configurationSlice.reducer;
