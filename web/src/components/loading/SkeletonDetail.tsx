const bar = { background: 'rgba(255, 255, 255, 0.08)' } as const;
const barSoft = { background: 'rgba(255, 255, 255, 0.05)' } as const;

export const SkeletonDetail = () => {
  return (
    <div className="space-y-6 animate-pulse">
      {/* Header Skeleton */}
      <div className="wf-app-card p-6">
        <div className="flex justify-between items-start">
          <div className="flex items-center space-x-3 flex-1">
            <div className="w-5 h-5 rounded" style={bar}></div>
            <div className="flex-1">
              <div className="h-5 rounded w-32 mb-2" style={bar}></div>
              <div className="h-3 rounded w-64" style={bar}></div>
            </div>
          </div>
          <div className="ml-4 flex items-center space-x-4">
            <div className="flex items-center space-x-2">
              <div className="w-2 h-2 rounded-full" style={bar}></div>
              <div className="h-3 rounded w-16" style={bar}></div>
            </div>
            <div className="h-6 rounded-full w-20" style={bar}></div>
          </div>
        </div>
      </div>

      {/* DAG Skeleton */}
      <div className="wf-app-card p-6">
        <div className="h-4 rounded w-32 mb-4" style={bar}></div>
        <div className="h-64 rounded-lg" style={barSoft}></div>
      </div>

      {/* State Inspector Skeleton */}
      <div className="wf-app-card p-6">
        <div className="h-4 rounded w-32 mb-4" style={bar}></div>
        <div className="space-y-2">
          <div className="h-3 rounded w-full" style={bar}></div>
          <div className="h-3 rounded w-5/6" style={bar}></div>
          <div className="h-3 rounded w-4/6" style={bar}></div>
        </div>
      </div>
    </div>
  );
};
