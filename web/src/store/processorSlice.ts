import { createSlice, createAsyncThunk } from '@reduxjs/toolkit';
import type { PayloadAction } from '@reduxjs/toolkit';
import { processorsAPI } from '../api/processors';
import type { ProcessorsState, Processor } from '../types/processor';

const initialState: ProcessorsState = {
  processors: [],
  currentProcessor: null,
  loading: false,
  error: null,
};

export const fetchProcessors = createAsyncThunk(
  'processors/fetchAll',
  async (_, { rejectWithValue }) => {
    try {
      const response = await processorsAPI.list();
      return response.processors || [];
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to fetch processors');
    }
  }
);

export const getProcessor = createAsyncThunk(
  'processors/get',
  async (processorId: string, { rejectWithValue }) => {
    try {
      const response = await processorsAPI.get(processorId);
      return response.processor;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to get processor');
    }
  }
);

export const createProcessor = createAsyncThunk(
  'processors/create',
  async (processor: Processor, { rejectWithValue }) => {
    try {
      const response = await processorsAPI.create(processor);
      return response.processor;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to create processor');
    }
  }
);

export const updateProcessor = createAsyncThunk(
  'processors/update',
  async (processor: Processor, { rejectWithValue }) => {
    try {
      const response = await processorsAPI.update(processor);
      return response.processor;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to update processor');
    }
  }
);

export const deleteProcessor = createAsyncThunk(
  'processors/delete',
  async (processorId: string, { rejectWithValue }) => {
    try {
      await processorsAPI.delete(processorId);
      return processorId;
    } catch (error: any) {
      return rejectWithValue(error.message || 'Failed to delete processor');
    }
  }
);

const processorSlice = createSlice({
  name: 'processors',
  initialState,
  reducers: {
    clearProcessorError: (state) => {
      state.error = null;
    },
  },
  extraReducers: (builder) => {
    // Fetch all processors
    builder.addCase(fetchProcessors.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(fetchProcessors.fulfilled, (state, action: PayloadAction<Processor[]>) => {
      state.loading = false;
      state.processors = action.payload;
    });
    builder.addCase(fetchProcessors.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Get single processor
    builder.addCase(getProcessor.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(getProcessor.fulfilled, (state, action: PayloadAction<Processor>) => {
      state.loading = false;
      state.currentProcessor = action.payload;
    });
    builder.addCase(getProcessor.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Create processor
    builder.addCase(createProcessor.pending, (state) => {
      state.loading = true;
      state.error = null;
    });
    builder.addCase(createProcessor.fulfilled, (state, action: PayloadAction<Processor>) => {
      state.loading = false;
      state.processors = [action.payload, ...state.processors];
    });
    builder.addCase(createProcessor.rejected, (state, action) => {
      state.loading = false;
      state.error = action.payload as string;
    });

    // Update processor
    builder.addCase(updateProcessor.fulfilled, (state, action: PayloadAction<Processor>) => {
      const index = state.processors.findIndex((p) => p.id === action.payload.id);
      if (index !== -1) {
        state.processors[index] = action.payload;
      }
      if (state.currentProcessor?.id === action.payload.id) {
        state.currentProcessor = action.payload;
      }
    });

    // Delete processor
    builder.addCase(deleteProcessor.pending, (state) => {
      state.error = null;
    });
    builder.addCase(deleteProcessor.fulfilled, (state, action: PayloadAction<string>) => {
      state.processors = state.processors.filter((p) => p.id !== action.payload);
    });
    builder.addCase(deleteProcessor.rejected, (state, action) => {
      state.error = action.payload as string;
    });
  },
});

export const { clearProcessorError } = processorSlice.actions;
export default processorSlice.reducer;
