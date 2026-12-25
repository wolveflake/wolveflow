export type TimeRange = '1h' | '6h' | '24h' | '7d' | '30d' | '90d';

export interface TimeRangeOption {
  value: TimeRange;
  label: string;
  dataPoints: number;
}

export const TIME_RANGE_OPTIONS: TimeRangeOption[] = [
  { value: '1h', label: 'Last 1 hour', dataPoints: 12 },
  { value: '6h', label: 'Last 6 hours', dataPoints: 12 },
  { value: '24h', label: 'Last 24 hours', dataPoints: 24 },
  { value: '7d', label: 'Last 7 days', dataPoints: 7 },
  { value: '30d', label: 'Last 30 days', dataPoints: 30 },
  { value: '90d', label: 'Last 90 days', dataPoints: 12 },
];

export interface WorkflowMetrics {
  // Workflow counts
  activeWorkflows: number;
  completedWorkflows: number;
  failedWorkflows: number;
  totalWorkflows: number;

  // Performance metrics (in milliseconds)
  latencyP50: number;
  latencyP95: number;
  latencyP99: number;
  avgDuration: number;

  // Request metrics
  totalRequests: number;
  failedRequests: number;
  successRate: number;

  // Cache metrics
  cacheHits: number;
  cacheMisses: number;
  cacheHitRate: number;
}

export interface WorkflowMetricsOverTime {
  timestamp: number;
  completed: number;
  failed: number;
  active: number;
}

export interface DurationDistribution {
  range: string;
  count: number;
}

export interface FailureReason {
  reason: string;
  count: number;
  percentage: number;
}

export interface MetricsDashboardData {
  overview: WorkflowMetrics;
  overviewTrends: {
    totalWorkflows: number;
    successRate: number;
    failedWorkflows: number;
    avgDuration: number;
  };
  overTime: WorkflowMetricsOverTime[];
  durationDistribution: DurationDistribution[];
  failureReasons: FailureReason[];
}
