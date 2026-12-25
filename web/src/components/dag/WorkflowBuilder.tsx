import dagre from 'dagre';
import { useMemo, useCallback, useEffect, useRef, useState } from 'react';
import {
  ReactFlow,
  Controls,
  Background,
  BackgroundVariant,
  Handle,
  MiniMap,
  Panel,
  Position,
  useReactFlow,
} from '@xyflow/react';
import type {
  Node,
  Edge,
  Connection,
  FitViewOptions,
  NodeProps,
  OnConnectStart,
  OnConnectStartParams,
} from '@xyflow/react';
import {
  Plus,
  Clock,
  Webhook,
  Hash,
  Send,
  Camera,
  Phone,
  Bell,
  Maximize2,
  Minimize2,
  MoreHorizontal,
  X,
} from 'lucide-react';
import '@xyflow/react/dist/style.css';
import { stepInputIds, type StepConfig } from '../../types/configuration';
import type { Trigger } from '../../types/trigger';

interface WorkflowBuilderNodeData extends Record<string, unknown> {
  label: React.ReactNode;
  sourceStepId: number | null;
  selected: boolean;
  isEntry?: boolean;
  isConnecting: boolean;
  isDisabledTarget: boolean;
  isMisconfigured: boolean;
  hasWarnings: boolean;
  warningMessages: string[];
  branches?: Array<{
    name: string;
    description?: string;
    isConnected: boolean;
  }>;
  onAddStepFrom: (sourceStepId: number | null, branchName?: string) => void;
}

interface WorkflowBuilderProps {
  steps: StepConfig[];
  stepWarnings?: Record<number, string[]>;
  selectedStepId: number | null;
  onStepClick: (stepId: number) => void;
  onConnectSteps: (
    sourceStepId: number | null,
    targetStepId: number,
    branchName?: string
  ) => void;
  onDisconnectSteps: (
    sourceStepId: number | null,
    targetStepId: number,
    branchName?: string
  ) => void;
  onAddStepFrom: (sourceStepId: number | null, branchName?: string) => void;

  // Trigger integration (all optional so existing call sites keep working).
  triggers?: Trigger[];
  triggerMisconfigured?: Record<string, boolean>;
  selectedTriggerId?: string | null;
  onTriggerClick?: (triggerId: string) => void;
  onAddTriggerClick?: () => void;
  onDetachTrigger?: (triggerId: string) => void;
  addTriggerDisabledReason?: string;
}

const WorkflowBuilderNode = ({
  data,
}: NodeProps<Node<WorkflowBuilderNodeData>>) => {
  const nodeStyle: React.CSSProperties = data.isMisconfigured
    ? {
        background: 'var(--wf-danger-bg)',
        borderColor: 'var(--wf-danger-text)',
      }
    : data.hasWarnings
      ? {
          background:
            'color-mix(in srgb, var(--wf-warning-bg) 85%, var(--wf-dag-node-bg))',
          borderColor: 'var(--wf-warning-text)',
        }
      : data.isDisabledTarget
        ? {
            background:
              'color-mix(in srgb, var(--wf-dag-node-bg) 88%, var(--wf-app-surface-muted))',
            borderColor: 'var(--wf-app-border)',
            opacity: 0.65,
          }
        : data.selected
          ? {
              background: 'var(--wf-primary-soft-bg)',
              borderColor: 'var(--wf-accent-strong)',
            }
          : {
              background: 'var(--wf-dag-node-bg)',
              borderColor: 'var(--wf-dag-node-border)',
            };

  return (
    <div
      className="relative min-w-[220px] rounded-[18px] border-2 px-4 py-3"
      style={{
        ...nodeStyle,
        color: 'var(--wf-app-text)',
        boxShadow: 'var(--wf-dag-node-shadow)',
      }}
      title={
        data.warningMessages.length > 0
          ? data.warningMessages.join('\n')
          : undefined
      }
    >
      {data.isEntry && (
        // Hidden target handle so cosmetic edges from trigger nodes can connect
        // to the entry node. Non-interactive — invisible and not draggable.
        <Handle
          type="target"
          position={Position.Left}
          id="trigger-target"
          isConnectable={false}
          style={{
            width: 1,
            height: 1,
            opacity: 0,
            pointerEvents: 'none',
            background: 'transparent',
            border: 'none',
          }}
        />
      )}
      {!data.isEntry && (
        <Handle
          type="target"
          position={Position.Left}
          className={`transition-transform duration-150 ${data.isDisabledTarget ? '' : 'hover:scale-125'}`}
          style={{
            width: 14,
            height: 14,
            borderRadius: 9999,
            background: data.isMisconfigured
              ? '#f87171'
              : data.hasWarnings
                ? '#facc15'
                : data.isDisabledTarget
                  ? 'color-mix(in srgb, var(--wf-app-text) 25%, transparent)'
                  : 'var(--wf-edge-stroke)',
            border: '2px solid var(--wf-dag-node-bg)',
          }}
        />
      )}

      {data.label}

      {(data.branches || []).length > 0 ? (
        <div className="mt-3 space-y-1.5 border-t border-slate-200 pt-2">
          {(data.branches || []).map((branch, index) => (
            <div
              key={`${index}-${branch.name}`}
              className="relative -mr-4 flex min-h-6 items-center justify-end px-2 pr-7 text-[10px]"
              title={
                branch.isConnected
                  ? `${branch.name} is connected`
                  : branch.description ||
                    `Connect ${branch.name || 'unnamed branch'}`
              }
            >
              <span className="w-full truncate text-right font-medium text-slate-700">
                {branch.name || 'unnamed branch'}
              </span>
              <Handle
                id={`branch:${encodeURIComponent(branch.name)}`}
                type="source"
                position={Position.Right}
                className="transition-transform duration-150 hover:scale-125"
                onClick={(event) => {
                  if (
                    data.isConnecting ||
                    branch.isConnected ||
                    !branch.name.trim()
                  )
                    return;
                  event.stopPropagation();
                  event.preventDefault();
                  data.onAddStepFrom(data.sourceStepId, branch.name);
                }}
                style={{
                  width: 18,
                  height: 18,
                  borderRadius: 9999,
                  background: branch.isConnected
                    ? 'var(--wf-success-text)'
                    : branch.name.trim()
                      ? 'var(--wf-accent)'
                      : 'var(--wf-app-border)',
                  border: '2px solid var(--wf-dag-node-bg)',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                }}
              >
                <Plus
                  size={9}
                  strokeWidth={2.5}
                  className="pointer-events-none text-white"
                />
              </Handle>
            </div>
          ))}
        </div>
      ) : (
        <Handle
          type="source"
          position={Position.Right}
          className="transition-transform duration-150 hover:scale-125"
          onClick={(event) => {
            if (data.isConnecting) return;
            event.stopPropagation();
            event.preventDefault();
            data.onAddStepFrom(data.sourceStepId);
          }}
          style={{
            width: 20,
            height: 20,
            borderRadius: 9999,
            background: data.isConnecting
              ? 'color-mix(in srgb, var(--wf-edge-stroke) 90%, transparent)'
              : 'var(--wf-accent)',
            border: '2px solid var(--wf-dag-node-bg)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
          }}
        >
          {data.isConnecting ? (
            <span className="pointer-events-none block w-2 h-2 rounded-full bg-white" />
          ) : (
            <Plus
              size={10}
              strokeWidth={2.5}
              className="pointer-events-none text-white"
            />
          )}
        </Handle>
      )}
    </div>
  );
};

const TRIGGER_TYPE_ICON: Record<string, React.ElementType> = {
  TRIGGER_TYPE_CRON: Clock,
  TRIGGER_TYPE_WEBHOOK: Webhook,
  TRIGGER_TYPE_SLACK: Hash,
  TRIGGER_TYPE_TELEGRAM: Send,
  TRIGGER_TYPE_INSTAGRAM: Camera,
  TRIGGER_TYPE_SNAPCHAT: Camera,
  TRIGGER_TYPE_WHATSAPP: Phone,
};

const TRIGGER_TYPE_LABEL: Record<string, string> = {
  TRIGGER_TYPE_CRON: 'Cron',
  TRIGGER_TYPE_WEBHOOK: 'Webhook',
  TRIGGER_TYPE_SLACK: 'Slack',
  TRIGGER_TYPE_TELEGRAM: 'Telegram',
  TRIGGER_TYPE_INSTAGRAM: 'Instagram',
  TRIGGER_TYPE_SNAPCHAT: 'Snapchat',
  TRIGGER_TYPE_WHATSAPP: 'WhatsApp',
};

interface TriggerNodeData extends Record<string, unknown> {
  variant: 'trigger' | 'add' | 'overflow';
  triggerId?: string;
  triggerType?: string;
  triggerName?: string;
  selected?: boolean;
  isMisconfigured?: boolean;
  disabled?: boolean;
  disabledTooltip?: string;
  overflowCount?: number;
  onDetach?: (triggerId: string) => void;
}

interface TriggerBandData extends Record<string, unknown> {
  width: number;
  height: number;
}

const TriggerBand = ({ data }: NodeProps<Node<TriggerBandData>>) => (
  <div
    className="relative pointer-events-none"
    style={{
      width: data.width,
      height: data.height,
      borderRadius: 8,
      background: 'rgba(250, 204, 21, 0.08)',
    }}
  >
    <div
      className="absolute left-4 top-3 text-[9px] font-semibold tracking-widest uppercase"
      style={{ color: 'rgba(120, 85, 0, 0.85)' }}
    >
      Triggers
    </div>
  </div>
);

// Node kinds that participate in the graph layout. Triggers render as canvas
// chrome, not as nodes, so they are not laid out and never skew fitView.
const LAID_OUT_TYPES = new Set(['workflowBuilderNode']);

/**
 * Positions the graph with dagre.
 *
 * The hand-rolled level layout this replaces put nodes in the right columns but
 * made no attempt to order them within a column, so edges crossed as soon as a
 * service fanned out. Dagre is React Flow's own recommendation for tree-shaped
 * graphs and orders each rank to minimise crossings.
 *
 * Left-to-right: a service reads as a pipeline, and wide-and-short fits the
 * page better than tall-and-narrow.
 *
 * `heightOf` reports each node's own rendered height. Feeding dagre one global
 * height — the tallest node's — used to inflate every row by however many
 * branches the single widest router had, which made a 30-step service several
 * thousand pixels tall and forced fitView down to an unreadable zoom.
 */
const layoutGraph = (
  nodes: Node[],
  edges: Edge[],
  nodeWidth: number,
  heightOf: (nodeId: string) => number
): Node[] => {
  const laidOut = nodes.filter((node) => LAID_OUT_TYPES.has(node.type ?? ''));
  const ids = new Set(laidOut.map((node) => node.id));

  const graph = new dagre.graphlib.Graph();
  graph.setDefaultEdgeLabel(() => ({}));
  graph.setGraph({
    rankdir: 'LR',
    // Dense graphs get tighter rows: past ~16 steps the gaps, not the nodes,
    // are what pushes the canvas past a readable zoom.
    nodesep: laidOut.length > 16 ? 28 : 48,
    ranksep: 110,
    marginx: 24,
    marginy: 24,
  });

  for (const node of laidOut) {
    graph.setNode(node.id, { width: nodeWidth, height: heightOf(node.id) });
  }
  for (const edge of edges) {
    if (ids.has(edge.source) && ids.has(edge.target)) {
      graph.setEdge(edge.source, edge.target);
    }
  }

  dagre.layout(graph);

  return nodes.map((node) => {
    if (!ids.has(node.id)) return node;
    const positioned = graph.node(node.id);
    if (!positioned) return node;
    // dagre reports centres; React Flow positions by top-left corner.
    return {
      ...node,
      position: {
        x: positioned.x - nodeWidth / 2,
        y: positioned.y - heightOf(node.id) / 2,
      },
    };
  });
};

const TRIGGER_NODE_WIDTH = 148;
const TRIGGER_NODE_HEIGHT = 44;

const TriggerNode = ({ data }: NodeProps<Node<TriggerNodeData>>) => {
  const variant = data.variant;

  if (variant === 'add' || variant === 'overflow') {
    const isOverflow = variant === 'overflow';
    const isInteractive = !isOverflow && !data.disabled;
    return (
      <div
        title={data.disabled ? data.disabledTooltip : undefined}
        className={`flex items-center justify-center border px-2.5 text-[11px] transition-shadow ${
          isInteractive ? 'cursor-pointer hover:shadow-sm' : ''
        }`}
        style={{
          width: TRIGGER_NODE_WIDTH,
          height: TRIGGER_NODE_HEIGHT,
          borderColor: 'rgba(180, 130, 0, 0.3)',
          color: 'rgba(120, 85, 0, 0.9)',
          background: '#ffffff',
          borderRadius: 4,
          opacity: data.disabled ? 0.55 : 1,
        }}
      >
        {isOverflow ? (
          <span className="inline-flex items-center gap-1">
            <MoreHorizontal size={10} strokeWidth={2} />+{data.overflowCount}{' '}
            more
          </span>
        ) : (
          <span className="inline-flex items-center gap-1">
            <Plus size={10} strokeWidth={2} />
            Add trigger
          </span>
        )}
      </div>
    );
  }

  const Icon = TRIGGER_TYPE_ICON[data.triggerType ?? ''] ?? Bell;
  const typeLabel = TRIGGER_TYPE_LABEL[data.triggerType ?? ''] ?? 'Trigger';
  const nameLabel = data.triggerName || '(unnamed)';

  const nodeStyle: React.CSSProperties = data.isMisconfigured
    ? {
        background: 'var(--wf-danger-bg)',
        boxShadow: '0 0 0 1px var(--wf-danger-text)',
      }
    : data.selected
      ? {
          background: '#ffffff',
          boxShadow: '0 0 0 1.5px var(--wf-accent-strong)',
        }
      : {
          background: '#ffffff',
          boxShadow: '0 1px 2px rgba(0, 0, 0, 0.04)',
        };

  const triggerId = data.triggerId;
  const detachHandler = data.onDetach;
  const canDetach = !!triggerId && !!detachHandler;

  return (
    <div
      className="group relative flex items-center px-2.5 py-1.5 cursor-pointer transition-shadow"
      title={data.disabled ? data.disabledTooltip : undefined}
      style={{
        ...nodeStyle,
        width: TRIGGER_NODE_WIDTH,
        height: TRIGGER_NODE_HEIGHT,
        color: 'var(--wf-app-text)',
        borderRadius: 4,
      }}
    >
      <div className="min-w-0 flex-1 text-left leading-tight">
        <div
          className="truncate text-[11px] font-medium"
          style={{ color: 'var(--wf-app-text)' }}
        >
          {nameLabel}
        </div>
        <div
          className="mt-0.5 flex items-center gap-1 truncate text-[9px]"
          style={{
            color: data.isMisconfigured
              ? 'var(--wf-danger-text)'
              : 'var(--wf-app-text-muted)',
          }}
        >
          <Icon size={9} strokeWidth={2} style={{ flexShrink: 0 }} />
          <span className="truncate">{typeLabel}</span>
        </div>
      </div>

      {canDetach && (
        <button
          type="button"
          aria-label="Detach trigger"
          title="Detach from this service (the trigger stays in the library)"
          onClick={(e) => {
            e.stopPropagation();
            detachHandler!(triggerId!);
          }}
          className="absolute -top-1.5 -right-1.5 hidden h-4 w-4 items-center justify-center rounded-full border border-slate-200 bg-white text-slate-500 shadow-sm transition-colors hover:border-red-300 hover:bg-red-50 hover:text-red-600 group-hover:flex"
        >
          <X size={9} strokeWidth={2.5} />
        </button>
      )}

      <Handle
        type="source"
        position={Position.Right}
        isConnectable={false}
        style={{
          width: 6,
          height: 6,
          borderRadius: 9999,
          background: 'var(--wf-edge-stroke)',
          border: 'none',
          right: -3,
          opacity: 0.6,
        }}
      />
    </div>
  );
};

const nodeTypes = {
  workflowBuilderNode: WorkflowBuilderNode,
  triggerNode: TriggerNode,
  triggerBand: TriggerBand,
};

const MAX_VISIBLE_TRIGGERS = 5;

const triggerNodeId = (triggerId: string) => `trigger-${triggerId}`;
const ADD_TRIGGER_NODE_ID = 'add-trigger';
const TRIGGER_OVERFLOW_NODE_ID = 'trigger-overflow';

function calculateLevels(steps: StepConfig[]): Map<number, number> {
  const byId = new Map<number, StepConfig>(
    steps.map((step) => [step.id, step])
  );
  const levels = new Map<number, number>();

  const getLevel = (
    stepId: number,
    visited: Set<number> = new Set()
  ): number => {
    if (levels.has(stepId)) return levels.get(stepId)!;
    if (visited.has(stepId)) return 0;

    visited.add(stepId);
    const step = byId.get(stepId);
    const inputs = step ? stepInputIds(step) : [];

    if (inputs.length === 0 || (inputs.length === 1 && inputs[0] === 0)) {
      levels.set(stepId, 0);
      return 0;
    }

    let maxInputLevel = -1;
    for (const inputId of inputs) {
      if (inputId === 0) continue;
      if (byId.has(inputId)) {
        maxInputLevel = Math.max(maxInputLevel, getLevel(inputId, visited));
      }
    }

    const level = maxInputLevel + 1;
    levels.set(stepId, level);
    return level;
  };

  for (const step of steps) {
    getLevel(step.id);
  }

  return levels;
}

function groupByLevel(levels: Map<number, number>): Map<number, number[]> {
  const groups = new Map<number, number[]>();
  for (const [stepId, level] of levels.entries()) {
    if (!groups.has(level)) groups.set(level, []);
    groups.get(level)!.push(stepId);
  }
  for (const [level, ids] of groups.entries()) {
    groups.set(
      level,
      ids.sort((a, b) => a - b)
    );
  }
  return groups;
}

// Delayed steps arrive as `duration_ms` from local/JSON editors and as
// `durationMs` (string) from the protobuf JSON API; render either.
const delayedDurationMs = (delayed: {
  duration_ms?: number | string;
  durationMs?: number | string;
}): string => {
  const value = delayed.duration_ms ?? delayed.durationMs;
  return value === undefined || value === null || value === ''
    ? '?'
    : String(value);
};

/**
 * Re-fits the viewport when the canvas changes size (entering or leaving full
 * screen). Lives inside <ReactFlow> so it can reach the flow instance.
 */
const RefitOnResize = ({
  signal,
  options,
}: {
  signal: unknown;
  options: FitViewOptions;
}) => {
  const { fitView } = useReactFlow();
  useEffect(() => {
    // One frame of slack so the container has taken its new size first.
    const id = window.setTimeout(() => {
      void fitView(options);
    }, 60);
    return () => window.clearTimeout(id);
    // `options` changes on every node update; refit only when the size does.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [signal, fitView]);
  return null;
};

export const WorkflowBuilder = ({
  steps,
  stepWarnings = {},
  selectedStepId,
  onStepClick,
  onConnectSteps,
  onDisconnectSteps,
  onAddStepFrom,
  triggers = [],
  triggerMisconfigured = {},
  selectedTriggerId = null,
  onTriggerClick,
  onAddTriggerClick,
  onDetachTrigger,
  addTriggerDisabledReason,
}: WorkflowBuilderProps) => {
  const [isConnecting, setIsConnecting] = useState(false);
  const [activeConnectionSourceStepId, setActiveConnectionSourceStepId] =
    useState<number | null | undefined>(undefined);
  const [isExpanded, setIsExpanded] = useState(false);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [containerWidth, setContainerWidth] = useState(0);
  const [viewportHeight, setViewportHeight] = useState(() =>
    typeof window === 'undefined' ? 900 : window.innerHeight
  );

  useEffect(() => {
    const element = containerRef.current;
    if (!element || typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver((entries) => {
      const width = entries[0]?.contentRect.width;
      if (width) setContainerWidth(width);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const onResize = () => setViewportHeight(window.innerHeight);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  useEffect(() => {
    if (!isExpanded) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setIsExpanded(false);
    };
    window.addEventListener('keydown', onKeyDown);
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      document.body.style.overflow = previousOverflow;
    };
  }, [isExpanded]);

  const isConnectionAllowed = useCallback(
    (sourceStepId: number | null | undefined, targetStepId: number) => {
      if (sourceStepId === undefined) return true;
      if (sourceStepId === null) return true;
      return targetStepId > sourceStepId;
    },
    []
  );

  const { nodes, edges, graphWidth, graphHeight } = useMemo(() => {
    const sortedSteps = [...steps].sort((a, b) => a.id - b.id);
    const stepIds = new Set(sortedSteps.map((step) => step.id));
    const levels = calculateLevels(sortedSteps);
    const levelGroups = groupByLevel(levels);

    // Keep conditional targets in the same vertical order as their source
    // handles. This prevents branch edges from crossing immediately after the
    // router when target step IDs were created in a different order.
    const branchPlacement = new Map<
      number,
      { sourceID: number; branchIndex: number }
    >();
    for (const target of sortedSteps) {
      for (const dependency of target.dependencies || []) {
        if (!dependency.branches?.length) continue;
        const source = sortedSteps.find(
          (step) => step.id === dependency.step_id
        );
        if (!source?.branches?.length) continue;
        const indexes = dependency.branches
          .map((branchName) =>
            source.branches!.findIndex(
              (branch) =>
                branch.name.trim().toLowerCase() ===
                branchName.trim().toLowerCase()
            )
          )
          .filter((index) => index >= 0);
        if (indexes.length > 0) {
          branchPlacement.set(target.id, {
            sourceID: source.id,
            branchIndex: Math.min(...indexes),
          });
          break;
        }
      }
    }
    for (const ids of levelGroups.values()) {
      ids.sort((leftID, rightID) => {
        const left = branchPlacement.get(leftID);
        const right = branchPlacement.get(rightID);
        if (left && right && left.sourceID === right.sourceID) {
          return left.branchIndex - right.branchIndex || leftID - rightID;
        }
        return leftID - rightID;
      });
    }

    let maxPerLevel = 1;
    for (const ids of levelGroups.values()) {
      maxPerLevel = Math.max(maxPerLevel, ids.length);
    }

    const nodeWidth = 220;
    const maxBranchCount = sortedSteps.reduce(
      (max, step) => Math.max(max, step.branches?.length || 0),
      0
    );
    // A node is a 72px card plus one 30px row per branch handle. Dagre gets the
    // per-node figure; the scaffolding below (which dagre then overrides) keeps
    // using the tallest so the trigger column still starts roughly centred.
    const heightForBranches = (branchCount: number) => 72 + branchCount * 30;
    const nodeHeight = heightForBranches(maxBranchCount);
    const nodeHeights = new Map<string, number>([
      ['entry', heightForBranches(0)],
    ]);
    for (const step of sortedSteps) {
      nodeHeights.set(
        String(step.id),
        heightForBranches(step.branches?.length || 0)
      );
    }
    const heightOf = (nodeId: string) => nodeHeights.get(nodeId) ?? nodeHeight;
    const horizontalGap = 110;
    const verticalGap = 48;
    const totalHeight =
      maxPerLevel * nodeHeight + (maxPerLevel - 1) * verticalGap;

    const builderNodes: Node[] = [
      {
        id: 'entry',
        type: 'workflowBuilderNode',
        position: {
          x: -nodeWidth - horizontalGap,
          y: (totalHeight - nodeHeight) / 2,
        },
        data: {
          label: (
            <div className="text-center">
              <div className="font-semibold text-sm">Entry</div>
              <div className="text-[10px] text-slate-500 mt-1">
                Trigger payload
              </div>
            </div>
          ),
          sourceStepId: null,
          selected: false,
          isEntry: true,
          isConnecting,
          isDisabledTarget: false,
          isMisconfigured: false,
          hasWarnings: false,
          warningMessages: [],
          onAddStepFrom,
        },
        selectable: false,
      },
    ];

    // Trigger stack: positioned to the left of the entry node. The entry node
    // remains the logical anchor so existing step/connection logic is untouched;
    // trigger nodes draw cosmetic dashed edges into entry for visual clarity.
    const triggerColumnX = -2 * (nodeWidth + horizontalGap) + 40;
    const triggerSlotHeight = TRIGGER_NODE_HEIGHT + 16;
    const visibleTriggers = triggers.slice(0, MAX_VISIBLE_TRIGGERS);
    const overflowCount = Math.max(0, triggers.length - MAX_VISIBLE_TRIGGERS);

    // The slot count includes visible triggers, optional overflow card,
    // and the add-trigger affordance.
    const slotCount =
      visibleTriggers.length +
      (overflowCount > 0 ? 1 : 0) +
      (onAddTriggerClick ? 1 : 0);

    const triggerStackHeight =
      slotCount > 0 ? slotCount * triggerSlotHeight - 16 : 0;
    const triggerStackTop = (totalHeight - triggerStackHeight) / 2;

    let slotIndex = 0;
    const triggerEdges: Edge[] = [];
    const cosmeticEdgeStyle: React.CSSProperties = {
      stroke: 'var(--wf-edge-stroke)',
      strokeWidth: 1.5,
      strokeDasharray: '4 4',
      opacity: 0.55,
    };

    for (const trigger of visibleTriggers) {
      const id = triggerNodeId(trigger.triggerId);
      builderNodes.push({
        id,
        type: 'triggerNode',
        position: {
          x: triggerColumnX,
          y: triggerStackTop + slotIndex * triggerSlotHeight,
        },
        data: {
          variant: 'trigger',
          triggerId: trigger.triggerId,
          triggerType: trigger.type,
          triggerName: trigger.name,
          selected: selectedTriggerId === trigger.triggerId,
          isMisconfigured: !!triggerMisconfigured[trigger.triggerId],
          onDetach: onDetachTrigger,
        },
        selectable: false,
        draggable: false,
      });
      triggerEdges.push({
        id: `e-${id}-entry`,
        source: id,
        target: 'entry',
        targetHandle: 'trigger-target',
        selectable: false,
        focusable: false,
        style: cosmeticEdgeStyle as Record<string, unknown>,
      });
      slotIndex++;
    }

    if (overflowCount > 0) {
      builderNodes.push({
        id: TRIGGER_OVERFLOW_NODE_ID,
        type: 'triggerNode',
        position: {
          x: triggerColumnX,
          y: triggerStackTop + slotIndex * triggerSlotHeight,
        },
        data: {
          variant: 'overflow',
          overflowCount,
        },
        selectable: false,
        draggable: false,
      });
      slotIndex++;
    }

    if (onAddTriggerClick) {
      const disabled = !!addTriggerDisabledReason;
      builderNodes.push({
        id: ADD_TRIGGER_NODE_ID,
        type: 'triggerNode',
        position: {
          x: triggerColumnX,
          y: triggerStackTop + slotIndex * triggerSlotHeight,
        },
        data: {
          variant: 'add',
          disabled,
          disabledTooltip: addTriggerDisabledReason,
        },
        selectable: false,
        draggable: false,
      });
      slotIndex++;
    }

    // Tinted "swim-lane" band behind the trigger column. Sized to wrap the
    // stack with padding, inserted at the front of the node array and given
    // a negative zIndex so React Flow renders it under the trigger pills.
    if (slotCount > 0) {
      const bandPaddingX = 24;
      const bandPaddingTop = 36; // extra room for the "TRIGGERS" header label
      const bandPaddingBottom = 24;
      const bandX = triggerColumnX - bandPaddingX;
      const bandY = triggerStackTop - bandPaddingTop;
      const bandWidth = TRIGGER_NODE_WIDTH + bandPaddingX * 2;
      const bandHeight =
        triggerStackHeight + bandPaddingTop + bandPaddingBottom;
      builderNodes.unshift({
        id: 'trigger-band',
        type: 'triggerBand',
        position: { x: bandX, y: bandY },
        data: { width: bandWidth, height: bandHeight },
        selectable: false,
        draggable: false,
        focusable: false,
        zIndex: -1,
      });
    }

    for (const step of sortedSteps) {
      const level = levels.get(step.id) ?? 0;
      const idsAtLevel = levelGroups.get(level) ?? [step.id];
      const index = idsAtLevel.indexOf(step.id);

      const levelHeight =
        idsAtLevel.length * nodeHeight + (idsAtLevel.length - 1) * verticalGap;
      const yStart = (totalHeight - levelHeight) / 2;
      const x = level * (nodeWidth + horizontalGap);
      const y = yStart + index * (nodeHeight + verticalGap);
      const isSelected = selectedStepId === step.id;
      const isDisabledTarget =
        isConnecting &&
        !isConnectionAllowed(activeConnectionSourceStepId, step.id);
      const hasValidIncoming = stepInputIds(step).some(
        (inputId) => inputId === 0 || stepIds.has(inputId)
      );
      const isMisconfigured = !hasValidIncoming;
      const lambdaURL = step.processor?.http?.lambdas?.[0]?.url;
      const warningMessages = stepWarnings[step.id] || [];
      const hasWarnings = !isMisconfigured && warningMessages.length > 0;

      builderNodes.push({
        id: String(step.id),
        type: 'workflowBuilderNode',
        position: { x, y },
        data: {
          label: (
            <div className="text-left">
              <div
                className="font-semibold text-sm truncate"
                style={{
                  color: isMisconfigured
                    ? 'var(--wf-danger-text)'
                    : hasWarnings
                      ? 'var(--wf-warning-text)'
                      : isDisabledTarget
                        ? 'var(--wf-app-text-muted)'
                        : 'var(--wf-app-text)',
                }}
              >
                {step.name}
              </div>
              <div
                className="text-[10px] mt-1 truncate"
                style={{
                  color: isMisconfigured
                    ? 'var(--wf-danger-text)'
                    : hasWarnings
                      ? 'var(--wf-warning-text)'
                      : 'var(--wf-app-text-muted)',
                  opacity: 0.75,
                }}
              >
                {step.processor_id
                  ? `processor: ${step.processor_id}`
                  : step.workflow_cfg_id
                    ? `sub-workflow: ${step.workflow_cfg_id}`
                    : step.workflow_cfg
                      ? `sub-workflow: ${step.workflow_cfg.name || 'inline'}`
                      : lambdaURL
                        ? `connector: ${lambdaURL.match(/\/v1\/([^/]+)/)?.[1] ?? lambdaURL.replace(/^https?:\/\//, '').split('/')[0]}`
                        : step.processor?.delayed
                          ? `delay: ${delayedDurationMs(step.processor.delayed)} ms`
                          : 'no execution selected'}
              </div>
            </div>
          ),
          sourceStepId: step.id,
          selected: isSelected,
          isConnecting,
          isDisabledTarget,
          isMisconfigured,
          hasWarnings,
          warningMessages,
          branches: step.branches?.map((branch) => ({
            ...branch,
            isConnected: sortedSteps.some((target) =>
              (target.dependencies || []).some(
                (dependency) =>
                  dependency.step_id === step.id &&
                  (dependency.branches || []).some(
                    (branchName) =>
                      branchName.trim().toLowerCase() ===
                      branch.name.trim().toLowerCase()
                  )
              )
            ),
          })),
          onAddStepFrom,
        },
      });
    }

    const builderEdges: Edge[] = [];
    for (const step of sortedSteps) {
      const targetId = String(step.id);
      const inputs = stepInputIds(step);

      for (const inputId of inputs) {
        const source = inputId === 0 ? 'entry' : String(inputId);
        if (inputId !== 0 && !sortedSteps.some((s) => s.id === inputId))
          continue;
        const dependency = step.dependencies?.find(
          (candidate) => candidate.step_id === inputId
        );
        const branchNames = dependency?.branches?.filter(Boolean) || [];
        const edgeBranches: Array<string | undefined> =
          branchNames.length > 0 ? branchNames : [undefined];

        for (const branchName of edgeBranches) {
          builderEdges.push({
            id: `e-${source}-${targetId}${branchName ? `-${encodeURIComponent(branchName)}` : ''}`,
            source,
            target: targetId,
            sourceHandle: branchName
              ? `branch:${encodeURIComponent(branchName)}`
              : undefined,
            label: branchName,
            data: branchName ? { branchName } : undefined,
            labelStyle: branchName
              ? {
                  fontSize: 10,
                  fontWeight: 600,
                  fill: 'var(--wf-app-text-muted)',
                  stroke: 'var(--wf-dag-canvas)',
                  strokeWidth: 4,
                  strokeLinejoin: 'round',
                  paintOrder: 'stroke',
                }
              : undefined,
            labelShowBg: false,
            style: {
              stroke: 'var(--wf-edge-stroke)',
              strokeWidth: 2.25,
              strokeLinecap: 'round',
              strokeLinejoin: 'round',
            },
          });
        }
      }
    }

    const allEdges = [...triggerEdges, ...builderEdges];

    // Lay the graph out with dagre, then slide the trigger column by however
    // far Entry moved. Triggers keep their arrangement and their dashed edges
    // into Entry — they just follow it instead of sitting at a coordinate the
    // hand-rolled layout happened to produce.
    const entryBefore = builderNodes.find(
      (node) => node.id === 'entry'
    )?.position;
    const laidOut = layoutGraph(builderNodes, allEdges, nodeWidth, heightOf);
    const entryAfter = laidOut.find((node) => node.id === 'entry')?.position;

    const dx = entryBefore && entryAfter ? entryAfter.x - entryBefore.x : 0;
    const dy = entryBefore && entryAfter ? entryAfter.y - entryBefore.y : 0;

    const positioned =
      dx || dy
        ? laidOut.map((node) =>
            LAID_OUT_TYPES.has(node.type ?? '')
              ? node
              : {
                  ...node,
                  position: {
                    x: node.position.x + dx,
                    y: node.position.y + dy,
                  },
                }
          )
        : laidOut;

    // Bounds of the laid-out graph, used to size the canvas so a wide service
    // gets vertical room instead of being shrunk to fit a fixed 640px box.
    let minX = Infinity;
    let maxX = -Infinity;
    let minY = Infinity;
    let maxY = -Infinity;
    for (const node of positioned) {
      if (!LAID_OUT_TYPES.has(node.type ?? '')) continue;
      const height = heightOf(node.id);
      minX = Math.min(minX, node.position.x);
      maxX = Math.max(maxX, node.position.x + nodeWidth);
      minY = Math.min(minY, node.position.y);
      maxY = Math.max(maxY, node.position.y + height);
    }
    const graphWidth = Number.isFinite(minX) ? maxX - minX : 0;
    const graphHeight = Number.isFinite(minY) ? maxY - minY : 0;

    return { nodes: positioned, edges: allEdges, graphWidth, graphHeight };
  }, [
    steps,
    stepWarnings,
    selectedStepId,
    isConnecting,
    activeConnectionSourceStepId,
    onAddStepFrom,
    isConnectionAllowed,
    triggers,
    triggerMisconfigured,
    selectedTriggerId,
    onAddTriggerClick,
    onDetachTrigger,
    addTriggerDisabledReason,
  ]);

  const handleConnect = useCallback(
    (connection: Connection) => {
      if (!connection.source || !connection.target) return;
      const targetStepId = Number(connection.target);
      if (Number.isNaN(targetStepId)) return;

      if (connection.source === 'entry') {
        onConnectSteps(null, targetStepId);
        return;
      }

      const sourceStepId = Number(connection.source);
      if (
        Number.isNaN(sourceStepId) ||
        !isConnectionAllowed(sourceStepId, targetStepId)
      )
        return;
      const branchName = connection.sourceHandle?.startsWith('branch:')
        ? decodeURIComponent(connection.sourceHandle.slice('branch:'.length))
        : undefined;
      onConnectSteps(sourceStepId, targetStepId, branchName);
    },
    [onConnectSteps, isConnectionAllowed]
  );

  const handleEdgeClick = useCallback(
    (_event: React.MouseEvent, edge: Edge) => {
      const targetStepId = Number(edge.target);
      if (Number.isNaN(targetStepId)) return;

      if (edge.source === 'entry') {
        onDisconnectSteps(null, targetStepId);
        return;
      }

      const sourceStepId = Number(edge.source);
      if (Number.isNaN(sourceStepId)) return;
      const branchName =
        typeof edge.data?.branchName === 'string'
          ? edge.data.branchName
          : undefined;
      onDisconnectSteps(sourceStepId, targetStepId, branchName);
    },
    [onDisconnectSteps]
  );

  const handleNodeClick = useCallback(
    (_event: React.MouseEvent, node: Node) => {
      if (node.id === ADD_TRIGGER_NODE_ID) {
        if (!addTriggerDisabledReason) onAddTriggerClick?.();
        return;
      }
      if (node.id === TRIGGER_OVERFLOW_NODE_ID) {
        return;
      }
      if (node.id.startsWith('trigger-')) {
        const triggerId = node.id.slice('trigger-'.length);
        onTriggerClick?.(triggerId);
        return;
      }
      const stepId = Number(node.id);
      if (!Number.isNaN(stepId)) {
        onStepClick(stepId);
      }
    },
    [onStepClick, onTriggerClick, onAddTriggerClick, addTriggerDisabledReason]
  );

  const handleConnectStart: OnConnectStart = useCallback(
    (_event, params: OnConnectStartParams) => {
      setIsConnecting(true);
      if (params.handleType !== 'source') {
        setActiveConnectionSourceStepId(undefined);
        return;
      }
      if (params.nodeId === 'entry') {
        setActiveConnectionSourceStepId(null);
        return;
      }
      const sourceStepId = Number(params.nodeId);
      setActiveConnectionSourceStepId(
        Number.isNaN(sourceStepId) ? undefined : sourceStepId
      );
    },
    []
  );

  const handleConnectEnd = useCallback(() => {
    setIsConnecting(false);
    setActiveConnectionSourceStepId(undefined);
  }, []);

  const isValidConnection = useCallback(
    (candidate: Connection | Edge) => {
      if (!candidate.source || !candidate.target) return false;
      const targetStepId = Number(candidate.target);
      if (Number.isNaN(targetStepId)) return false;
      if (candidate.source === 'entry') return true;
      const sourceStepId = Number(candidate.source);
      if (Number.isNaN(sourceStepId)) return false;
      return isConnectionAllowed(sourceStepId, targetStepId);
    },
    [isConnectionAllowed]
  );

  const laidOutCount = useMemo(
    () => nodes.filter((node) => LAID_OUT_TYPES.has(node.type ?? '')).length,
    [nodes]
  );
  const showMiniMap = laidOutCount > 12;

  const fitViewOptions = useMemo<FitViewOptions>(
    () => ({
      maxZoom: 1.2,
      // Floor the initial fit: a 30-step service used to open at ~0.1, where
      // every node is an unreadable smudge. Below this the graph overflows and
      // the minimap takes over as the way to move around it.
      minZoom: 0.3,
      padding: 0.15,
      nodes: nodes.filter((node) => LAID_OUT_TYPES.has(node.type ?? '')),
    }),
    [nodes]
  );

  // The canvas grows with the graph instead of squeezing every service into a
  // fixed box: tall graphs get vertical room up to ~72% of the viewport, so the
  // zoom needed to see the whole thing stays legible.
  const canvasHeight = useMemo(() => {
    if (isExpanded) return undefined;
    const ceiling = Math.max(420, Math.round(viewportHeight * 0.72));
    if (!graphHeight) return 320;
    // Zoom at which the graph fills the available width; the height that shows
    // the whole graph at that zoom is what the canvas wants to be.
    const widthZoom =
      containerWidth > 0 && graphWidth > 0
        ? Math.min(1, (containerWidth - 48) / graphWidth)
        : 1;
    const wanted = graphHeight * widthZoom + 96;
    return Math.round(Math.min(ceiling, Math.max(320, wanted)));
  }, [graphHeight, graphWidth, containerWidth, viewportHeight, isExpanded]);

  const flow = (
    <div
      ref={containerRef}
      className={
        isExpanded
          ? 'h-full w-full overflow-hidden rounded-xl border border-slate-200 bg-[var(--wf-dag-canvas)]'
          : 'rounded-2xl border border-slate-200 bg-[var(--wf-dag-canvas)] shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]'
      }
      style={isExpanded ? undefined : { height: canvasHeight }}
    >
      <ReactFlow<Node, Edge>
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        fitView
        fitViewOptions={fitViewOptions}
        // Large services still need to zoom out a long way; the fitView floor
        // above keeps the initial view from collapsing to unreadable dots.
        minZoom={0.1}
        maxZoom={1.2}
        onConnect={handleConnect}
        onConnectStart={handleConnectStart}
        onConnectEnd={handleConnectEnd}
        isValidConnection={isValidConnection}
        onEdgeClick={handleEdgeClick}
        onNodeClick={handleNodeClick}
        nodesConnectable
        nodesDraggable={false}
        elementsSelectable={false}
        attributionPosition="top-left"
      >
        <Controls />
        {showMiniMap && (
          <MiniMap
            position="bottom-right"
            pannable
            zoomable
            ariaLabel="Service map"
            nodeStrokeWidth={3}
            nodeColor="var(--wf-dag-node-border)"
            maskColor="rgba(148, 163, 184, 0.18)"
            style={{
              background: 'var(--wf-dag-canvas)',
              border: '1px solid var(--wf-app-border)',
              borderRadius: 8,
            }}
          />
        )}
        <Panel position="top-right">
          <button
            type="button"
            onClick={() => setIsExpanded((value) => !value)}
            title={
              isExpanded ? 'Exit full screen (Esc)' : 'Expand to full screen'
            }
            aria-label={
              isExpanded ? 'Exit full screen' : 'Expand to full screen'
            }
            className="flex h-7 w-7 items-center justify-center rounded-md border border-slate-200 bg-white text-slate-500 shadow-sm transition-colors hover:text-slate-800"
          >
            {isExpanded ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
          </button>
        </Panel>
        <Background
          variant={BackgroundVariant.Lines}
          gap={24}
          size={1}
          lineWidth={1}
          color="var(--wf-dag-canvas-grid)"
        />
        <RefitOnResize signal={isExpanded} options={fitViewOptions} />
      </ReactFlow>
    </div>
  );

  if (!isExpanded) return flow;

  return (
    <div
      className="fixed inset-0 z-50 flex flex-col gap-2 p-4"
      style={{ background: 'var(--wf-app-surface, #ffffff)' }}
    >
      <div className="flex items-center justify-between">
        <h2 className="text-xs font-semibold text-slate-700">
          Visual Service Builder
        </h2>
        <button
          type="button"
          onClick={() => setIsExpanded(false)}
          className="flex items-center space-x-1 rounded-md border border-slate-200 px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-50"
        >
          <Minimize2 size={12} />
          <span>Exit full screen</span>
        </button>
      </div>
      <div className="min-h-0 flex-1">{flow}</div>
    </div>
  );
};

export default WorkflowBuilder;
