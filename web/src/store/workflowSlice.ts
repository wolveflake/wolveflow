import { createSlice, createAsyncThunk } from '@reduxjs/toolkit';
import type { PayloadAction } from '@reduxjs/toolkit';
import { workflowsAPI } from '../api';
import type { WorkflowsState, TriggerWorkflowRequest, WorkflowState } from '../types';

// Initial state
const initialState: WorkflowsState = {
  workflows: [],
  currentWorkflow: null,
  loading: false,
  loadingMore: false,
  error: null,
  nextPageToken: '',
};

// Async thunks
export const triggerWorkflow = createAsyncThunk(
  'workflows/trigger',
  async (request: TriggerWorkflowRequest, { rejectWithValue }) => {
    try {
      const response = await workflowsAPI.trigger(request);
      return response;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to trigger workflow');
    }
  }
);

export const fetchWorkflows = createAsyncThunk(
  'workflows/fetchAll',
  async (_, { rejectWithValue }) => {
    try {
      const response = await workflowsAPI.list();
      return { workflows: response.workflows || [], nextPageToken: response.nextPageToken };
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch workflows');
    }
  }
);

export const fetchMoreWorkflows = createAsyncThunk(
  'workflows/fetchMore',
  async ({ pageSize, pageToken }: { pageSize?: number; pageToken: string }, { rejectWithValue }) => {
    try {
      const response = await workflowsAPI.list(pageSize, pageToken);
      return { workflows: response.workflows || [], nextPageToken: response.nextPageToken };
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch more workflows');
    }
  }
);

export const fetchWorkflowState = createAsyncThunk(
  'workflows/fetchState',
  async (workflowId: string, { rejectWithValue }) => {
    try {
      const state = await workflowsAPI.getState(workflowId);
      return state;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch workflow state');
    }
  }
);

export const cancelWorkflow = createAsyncThunk(
  'workflows/cancel',
  async (workflowId: string, { rejectWithValue }) => {
    try {
      const response = await workflowsAPI.cancel(workflowId);
      return response.workflowState;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to cancel workflow');
    }
  }
);

export const retryWorkflow = createAsyncThunk(
  'workflows/retry',
  async (workflowId: string, { rejectWithValue }) => {
    try {
      const response = await workflowsAPI.retry(workflowId);
      return response.workflowId;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to retry workflow');
    }
  }
);

// Slice
const workflowSlice = createSlice({
  name: 'workflows',
  initialState,
  reducers: {
    setCurrentWorkflow: (state, action: PayloadAction<WorkflowState | null>) => {
      state.currentWorkflow = action.payload;
    },
    updateWorkflowState: (state, action: PayloadAction<WorkflowState>) => {
      // Update workflow in list if it exists
      const index = state.workflows.findIndex(
        (w) => w.workflowId === action.payload.workflowId
      );
      if (index !== -1) {
        state.workflows[index] = action.payload;
      } else {
        state.workflows.push(action.payload);
      }

      // Update current workflow if it matches
      if (state.currentWorkflow?.workflowId === action.payload.workflowId) {
        state.currentWorkflow = action.payload;
      }
    },
    clearError: (state) => {
      state.error = null;
    },
  },
  extraReducers: (builder) => {
    // Trigger workflow
    builder.addCase(triggerWorkflow.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(triggerWorkflow.fulfilled, (state) => {
      state.loading = false;
      state.error = null;
      // Workflow was triggered successfully - workflowId is in the response
    });
    builder.addCase(triggerWorkflow.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Fetch workflow state
    builder.addCase(fetchWorkflowState.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(fetchWorkflowState.fulfilled, (state, action: PayloadAction<WorkflowState>) => {
      state.loading = false;
      state.currentWorkflow = action.payload;

      // Add/update in workflows list
      const index = state.workflows.findIndex(
        (w) => w.workflowId === action.payload.workflowId
      );
      if (index !== -1) {
        state.workflows[index] = action.payload;
      } else {
        state.workflows.push(action.payload);
      }
    });
    builder.addCase(fetchWorkflowState.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Fetch all workflows
    builder.addCase(fetchWorkflows.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(fetchWorkflows.fulfilled, (state, action: PayloadAction<{ workflows: WorkflowState[]; nextPageToken: string }>) => {
      state.loading = false;
      state.workflows = action.payload.workflows;
      state.nextPageToken = action.payload.nextPageToken;
    });
    builder.addCase(fetchWorkflows.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Fetch more workflows (pagination)
    builder.addCase(fetchMoreWorkflows.pending, (state) => {
      state.loadingMore = true;
      state.error = null;
    });
    builder.addCase(fetchMoreWorkflows.fulfilled, (state, action: PayloadAction<{ workflows: WorkflowState[]; nextPageToken: string }>) => {
      state.loadingMore = false;
      // Append new workflows, dedup by workflowId
      const existingIds = new Set(state.workflows.map(w => w.workflowId));
      for (const wf of action.payload.workflows) {
        if (!existingIds.has(wf.workflowId)) {
          state.workflows.push(wf);
        }
      }
      state.nextPageToken = action.payload.nextPageToken;
    });
    builder.addCase(fetchMoreWorkflows.rejected, (state, action) => {
      state.loadingMore = false;
      state.error = action.payload as string;
    });

    // Cancel workflow
    builder.addCase(cancelWorkflow.pending, (state) => {
      state.error = null;
    });
    builder.addCase(cancelWorkflow.fulfilled, (state, action: PayloadAction<WorkflowState>) => {
      const index = state.workflows.findIndex(
        (w) => w.workflowId === action.payload.workflowId
      );
      if (index !== -1) {
        state.workflows[index] = action.payload;
      }
      if (state.currentWorkflow?.workflowId === action.payload.workflowId) {
        state.currentWorkflow = action.payload;
      }
    });
    builder.addCase(cancelWorkflow.rejected, (state, action) => {
      state.error = action.payload as string;
    });

    // Retry workflow — no state change needed (caller navigates to new workflow)
    builder.addCase(retryWorkflow.pending, (state) => {
      state.error = null;
    });
    builder.addCase(retryWorkflow.rejected, (state, action) => {
      state.error = action.payload as string;
    });
  },
});

export const { setCurrentWorkflow, updateWorkflowState, clearError } = workflowSlice.actions;
export default workflowSlice.reducer;
