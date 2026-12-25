// Re-export all types
export * from './workflow';
export * from './metrics';
export * from './team';

// Common API error response
export interface ErrorResponse {
  error: string;
}
