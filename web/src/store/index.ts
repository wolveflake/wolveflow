import { configureStore } from '@reduxjs/toolkit';
import workflowReducer from './workflowSlice';
import triggerReducer from './triggerSlice';
import configurationReducer from './configurationSlice';
import processorReducer from './processorSlice';
import secretReducer from './secretSlice';

export const store = configureStore({
  reducer: {
    workflows: workflowReducer,
    triggers: triggerReducer,
    configurations: configurationReducer,
    processors: processorReducer,
    secrets: secretReducer,
  },
});

// Infer types from the store itself
export type RootState = ReturnType<typeof store.getState>;
export type AppDispatch = typeof store.dispatch;

// Re-export actions for convenience
export {
  triggerWorkflow,
  fetchWorkflows,
  fetchMoreWorkflows,
  fetchWorkflowState,
  cancelWorkflow,
  retryWorkflow,
  setCurrentWorkflow,
  updateWorkflowState,
  clearError as clearWorkflowError,
} from './workflowSlice';

export {
  fetchTriggers,
  getTrigger,
  createTrigger,
  updateTrigger,
  deleteTrigger,
  enableTrigger,
  disableTrigger,
  fetchExecutions,
  manualTrigger,
  clearTriggerError,
} from './triggerSlice';

export {
  fetchConfigurations,
  getConfiguration,
  saveConfiguration,
  deleteConfiguration,
  clearConfigurationError,
  setCurrentConfiguration,
} from './configurationSlice';

export {
  fetchProcessors,
  getProcessor,
  createProcessor,
  updateProcessor,
  deleteProcessor,
  clearProcessorError,
} from './processorSlice';

export {
  fetchSecrets,
  createSecret,
  deleteSecret,
  deleteSecretKey,
  updateSecretKey,
  clearSecretError,
} from './secretSlice';
