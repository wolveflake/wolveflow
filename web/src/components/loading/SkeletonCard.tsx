const bar = { background: 'rgba(255, 255, 255, 0.08)' } as const;

export const SkeletonCard = () => {
  return (
    <div className="wf-app-card animate-pulse p-6">
      <div className="flex items-center justify-between">
        <div className="flex items-center space-x-3 flex-1">
          <div className="w-10 h-10 rounded-lg flex-shrink-0" style={bar}></div>

          <div className="flex-1 min-w-0">
            <div className="h-4 rounded w-3/4 mb-2" style={bar}></div>
            <div className="h-3 rounded w-1/2" style={bar}></div>
          </div>
        </div>

        <div className="ml-4 flex items-center space-x-4">
          <div className="h-3 rounded w-24" style={bar}></div>
          <div className="h-6 rounded-full w-20" style={bar}></div>
        </div>
      </div>
    </div>
  );
};

export const SkeletonCardList = ({ count = 3 }: { count?: number }) => {
  return (
    <div className="wf-app-card overflow-hidden">
      <div
        className="divide-y"
        style={{ borderColor: 'var(--wf-app-border)' }}
      >
        {Array.from({ length: count }).map((_, index) => (
          <div
            key={index}
            className="px-6 py-5"
            style={{ borderTop: index === 0 ? 'none' : '1px solid var(--wf-app-border)' }}
          >
            <SkeletonCard />
          </div>
        ))}
      </div>
    </div>
  );
};
