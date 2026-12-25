import { createSlice, createAsyncThunk } from '@reduxjs/toolkit';
import type { PayloadAction } from '@reduxjs/toolkit';
import { triggersAPI } from '../api/triggers';
import type { TriggersState, Trigger, TriggerRuntimeInfo, TriggerExecution } from '../types/trigger';

const initialState: TriggersState = {
  triggers: [],
  currentTrigger: null,
  runtimeInfo: null,
  executions: [],
  loading: false,
  error: null,
};

export const fetchTriggers = createAsyncThunk(
  'triggers/fetchAll',
  async (_, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.list();
      return response.triggers || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch triggers');
    }
  }
);

export const getTrigger = createAsyncThunk(
  'triggers/get',
  async (triggerId: string, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.get(triggerId);
      return response;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to get trigger');
    }
  }
);

export const deleteTrigger = createAsyncThunk(
  'triggers/delete',
  async (triggerId: string, { rejectWithValue }) => {
    try {
      await triggersAPI.delete(triggerId);
      return triggerId;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to delete trigger');
    }
  }
);

export const enableTrigger = createAsyncThunk(
  'triggers/enable',
  async (triggerId: string, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.enable(triggerId);
      return response.trigger;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to enable trigger');
    }
  }
);

export const disableTrigger = createAsyncThunk(
  'triggers/disable',
  async (triggerId: string, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.disable(triggerId);
      return response.trigger;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to disable trigger');
    }
  }
);

export const fetchExecutions = createAsyncThunk(
  'triggers/fetchExecutions',
  async (triggerId: string, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.listExecutions(triggerId);
      return response.executions || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch executions');
    }
  }
);

export const createTrigger = createAsyncThunk(
  'triggers/create',
  async (trigger: Partial<Trigger>, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.create(trigger);
      return response.trigger;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to create trigger');
    }
  }
);

export const updateTrigger = createAsyncThunk(
  'triggers/update',
  async (trigger: Partial<Trigger>, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.update(trigger);
      return response.trigger;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to update trigger');
    }
  }
);

export const manualTrigger = createAsyncThunk(
  'triggers/manualTrigger',
  async (triggerId: string, { rejectWithValue }) => {
    try {
      const response = await triggersAPI.manualTrigger(triggerId);
      return response.workflowId;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to trigger manually');
    }
  }
);

const triggerSlice = createSlice({
  name: 'triggers',
  initialState,
  reducers: {
    clearTriggerError: (state) => {
      state.error = null;
    },
  },
  extraReducers: (builder) => {
    // Fetch all triggers
    builder.addCase(fetchTriggers.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(fetchTriggers.fulfilled, (state, action: PayloadAction<Trigger[]>) => {
      state.loading = false;
      state.triggers = action.payload;
    });
    builder.addCase(fetchTriggers.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Get single trigger
    builder.addCase(getTrigger.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(getTrigger.fulfilled, (state, action: PayloadAction<{ trigger: Trigger; runtimeInfo: TriggerRuntimeInfo }>) => {
      state.loading = false;
      state.currentTrigger = action.payload.trigger;
      state.runtimeInfo = action.payload.runtimeInfo;
    });
    builder.addCase(getTrigger.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Delete trigger
    builder.addCase(deleteTrigger.fulfilled, (state, action: PayloadAction<string>) => {
      state.triggers = state.triggers.filter((t) => t.triggerId !== action.payload);
    });

    // Enable trigger
    builder.addCase(enableTrigger.fulfilled, (state, action: PayloadAction<Trigger>) => {
      const index = state.triggers.findIndex((t) => t.triggerId === action.payload.triggerId);
      if (index !== -1) {
        state.triggers[index] = action.payload;
      }
      if (state.currentTrigger?.triggerId === action.payload.triggerId) {
        state.currentTrigger = action.payload;
      }
    });

    // Disable trigger
    builder.addCase(disableTrigger.fulfilled, (state, action: PayloadAction<Trigger>) => {
      const index = state.triggers.findIndex((t) => t.triggerId === action.payload.triggerId);
      if (index !== -1) {
        state.triggers[index] = action.payload;
      }
      if (state.currentTrigger?.triggerId === action.payload.triggerId) {
        state.currentTrigger = action.payload;
      }
    });

    // Update trigger
    builder.addCase(updateTrigger.fulfilled, (state, action: PayloadAction<Trigger>) => {
      const index = state.triggers.findIndex((t) => t.triggerId === action.payload.triggerId);
      if (index !== -1) {
        state.triggers[index] = action.payload;
      }
      if (state.currentTrigger?.triggerId === action.payload.triggerId) {
        state.currentTrigger = action.payload;
      }
    });

    // Create trigger
    builder.addCase(createTrigger.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(createTrigger.fulfilled, (state, action: PayloadAction<Trigger>) => {
      state.loading = false;
      state.triggers = [action.payload, ...state.triggers];
    });
    builder.addCase(createTrigger.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Fetch executions
    builder.addCase(fetchExecutions.pending, (state) => {
      state.loading = true;
    });
    builder.addCase(fetchExecutions.fulfilled, (state, action: PayloadAction<TriggerExecution[]>) => {
      state.loading = false;
      state.executions = action.payload;
    });
    builder.addCase(fetchExecutions.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });
  },
});

export const { clearTriggerError } = triggerSlice.actions;
export default triggerSlice.reducer;
