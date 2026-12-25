import { useEffect, useMemo, useCallback } from 'react';
import {
  ReactFlow,
  ReactFlowProvider,
  Controls,
  Background,
  useNodesState,
  useEdgesState,
  BackgroundVariant,
} from '@xyflow/react';
import type { Node, Edge, NodeMouseHandler } from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import type { WorkflowState, StepInfo } from '../../types';

interface DAGViewerProps {
  workflow: WorkflowState | null;
  selectedStepId?: number | null;
  onStepClick?: (stepId: number) => void;
}

// Calculate the depth (level) of each step based on inputs
function calculateStepLevels(steps: Record<number, StepInfo>): Map<number, number> {
  const levels = new Map<number, number>();
  const stepIds = Object.keys(steps).map(Number).sort((a, b) => a - b);

  // Calculate level for each step (longest path from any root)
  function getLevel(stepId: number, visited: Set<number> = new Set()): number {
    if (levels.has(stepId)) return levels.get(stepId)!;
    if (visited.has(stepId)) return 0; // Cycle detection

    visited.add(stepId);
    const step = steps[stepId];
    const inputs = step?.inputs || [];

    if (inputs.length === 0 || (inputs.length === 1 && inputs[0] === 0)) {
      // Root step (depends only on entry point 0)
      levels.set(stepId, 0);
      return 0;
    }

    // Level is max of input levels + 1
    let maxInputLevel = -1;
    for (const inputId of inputs) {
      if (inputId === 0) continue; // Skip entry point
      if (steps[inputId]) {
        maxInputLevel = Math.max(maxInputLevel, getLevel(inputId, visited));
      }
    }

    const level = maxInputLevel + 1;
    levels.set(stepId, level);
    return level;
  }

  for (const stepId of stepIds) {
    getLevel(stepId);
  }

  return levels;
}

// Group steps by their level
function groupStepsByLevel(levels: Map<number, number>): Map<number, number[]> {
  const groups = new Map<number, number[]>();

  for (const [stepId, level] of levels) {
    if (!groups.has(level)) {
      groups.set(level, []);
    }
    groups.get(level)!.push(stepId);
  }

  // Sort steps within each level by ID for consistent ordering
  for (const [level, stepIds] of groups) {
    groups.set(level, stepIds.sort((a, b) => a - b));
  }

  return groups;
}

export const DAGViewer = (props: DAGViewerProps) => (
  <ReactFlowProvider>
    <DAGViewerInner {...props} />
  </ReactFlowProvider>
);

const DAGViewerInner = ({ workflow, selectedStepId, onStepClick }: DAGViewerProps) => {
  const { nodes: initialNodes, edges: initialEdges } = useMemo(() => {
    if (!workflow || !workflow.steps) {
      return { nodes: [], edges: [] };
    }

    const steps = workflow.steps;

    // Filter out the "Entry" step as it's represented by our Start node
    const entryStepId = Object.entries(steps).find(([, step]) => (step.name || '').toLowerCase() === 'entry')?.[0];
    const filteredSteps: Record<number, StepInfo> = {};
    for (const [stepIdStr, step] of Object.entries(steps)) {
      if ((step.name || '').toLowerCase() !== 'entry') {
        filteredSteps[Number(stepIdStr)] = step;
      }
    }

    const stepEntries = Object.entries(filteredSteps).sort(([a], [b]) => Number(a) - Number(b));

    // Calculate levels and groups (use filtered steps)
    const levels = calculateStepLevels(filteredSteps);
    const levelGroups = groupStepsByLevel(levels);

    // Calculate max width needed for any level
    let maxStepsInLevel = 0;
    for (const stepIds of levelGroups.values()) {
      maxStepsInLevel = Math.max(maxStepsInLevel, stepIds.length);
    }

    const nodeWidth = 180;
    const nodeHeight = 60;
    const horizontalGap = 50;
    const verticalGap = 100;
    const totalWidth = maxStepsInLevel * nodeWidth + (maxStepsInLevel - 1) * horizontalGap;

    // Find root steps (steps with input 0 or the filtered Entry step) and terminal steps (steps with no outgoing edges)
    const rootSteps: number[] = [];
    const stepsWithOutputs = new Set<number>();
    const entryStepIdNum = entryStepId ? Number(entryStepId) : null;

    for (const [stepIdStr, step] of stepEntries) {
      const stepId = Number(stepIdStr);
      const inputs = step.inputs || [];

      // Check if this step depends on entry point (0) or the filtered Entry step
      const dependsOnEntry = inputs.includes(0) ||
                             inputs.length === 0 ||
                             (entryStepIdNum !== null && inputs.includes(entryStepIdNum));
      if (dependsOnEntry) {
        rootSteps.push(stepId);
      }

      // Track which steps have outputs (are inputs to other steps)
      for (const inputId of inputs) {
        if (inputId !== 0 && inputId !== entryStepIdNum) {
          stepsWithOutputs.add(inputId);
        }
      }
    }

    // Terminal steps are those that don't appear as inputs to any other step
    const terminalSteps: number[] = [];
    for (const [stepIdStr] of stepEntries) {
      const stepId = Number(stepIdStr);
      if (!stepsWithOutputs.has(stepId)) {
        terminalSteps.push(stepId);
      }
    }

    // Determine Entry and End node colors based on workflow state
    const allSteps = stepEntries.map(([, step]) => step);
    const anyStepStarted = allSteps.some(step => step.status !== 'pending');
    const allStepsCompleted = allSteps.length > 0 && allSteps.every(step => step.status === 'completed');

    const entryColor = anyStepStarted ? '#10B981' : '#9CA3AF'; // Green if started, gray otherwise
    const endColor = allStepsCompleted ? '#10B981' : '#9CA3AF'; // Green if all completed, gray otherwise

    // Find max level for positioning End node
    let maxLevel = 0;
    for (const level of levels.values()) {
      maxLevel = Math.max(maxLevel, level);
    }

    // Create nodes with calculated positions
    const nodes: Node[] = [];

    // Add Start node at the top
    const entryNodeWidth = 100;
    nodes.push({
      id: 'start',
      data: {
        label: (
          <div className="text-center">
            <div className="font-semibold text-sm">Start</div>
          </div>
        )
      },
      position: { x: (totalWidth - entryNodeWidth) / 2, y: -nodeHeight - verticalGap },
      style: {
        background: `color-mix(in srgb, ${entryColor} 14%, var(--wf-dag-node-bg))`,
        border: `1px solid ${entryColor}`,
        borderRadius: '18px',
        boxShadow: 'var(--wf-dag-node-shadow)',
        padding: '12px 18px',
        minWidth: `${entryNodeWidth}px`,
      },
    });

    for (const [stepIdStr, step] of stepEntries) {
      const stepId = Number(stepIdStr);
      const level = levels.get(stepId) ?? 0;
      const stepsAtLevel = levelGroups.get(level) ?? [stepId];
      const indexInLevel = stepsAtLevel.indexOf(stepId);
      const isSelected = selectedStepId === stepId;

      // Calculate x position to center steps at this level
      const levelWidth = stepsAtLevel.length * nodeWidth + (stepsAtLevel.length - 1) * horizontalGap;
      const levelStartX = (totalWidth - levelWidth) / 2;
      const x = levelStartX + indexInLevel * (nodeWidth + horizontalGap);
      const y = level * (nodeHeight + verticalGap);

      const statusLabel = step.status.charAt(0).toUpperCase() + step.status.slice(1);

      nodes.push({
        id: stepIdStr,
        data: {
          label: (
            <div className="text-center">
              <div className="font-semibold text-sm">{step.name}</div>
              <div className="text-xs mt-1" style={{ color: step.color }}>
                {statusLabel}
              </div>
            </div>
          )
        },
        position: { x, y },
        selected: isSelected,
        style: {
          background: `color-mix(in srgb, ${step.color} 14%, var(--wf-dag-node-bg))`,
          border: `1px solid ${step.color}`,
          borderRadius: '18px',
          boxShadow: isSelected
            ? '0 0 0 2px var(--wf-dag-selected-border), 0 0 0 6px var(--wf-dag-selected-ring), var(--wf-dag-node-shadow), 0 0 28px var(--wf-dag-selected-glow)'
            : 'var(--wf-dag-node-shadow)',
          padding: '12px 18px',
          minWidth: `${nodeWidth}px`,
          cursor: onStepClick ? 'pointer' : 'default',
          zIndex: isSelected ? 2 : 1,
        },
      });
    }

    // Add Finish node at the bottom
    const endNodeWidth = 100;
    nodes.push({
      id: 'finish',
      data: {
        label: (
          <div className="text-center">
            <div className="font-semibold text-sm">Finish</div>
          </div>
        )
      },
      position: { x: (totalWidth - endNodeWidth) / 2, y: (maxLevel + 1) * (nodeHeight + verticalGap) },
      style: {
        background: `color-mix(in srgb, ${endColor} 14%, var(--wf-dag-node-bg))`,
        border: `1px solid ${endColor}`,
        borderRadius: '18px',
        boxShadow: 'var(--wf-dag-node-shadow)',
        padding: '12px 18px',
        minWidth: `${endNodeWidth}px`,
      },
    });

    // Create edges based on inputs
    const edges: Edge[] = [];

    // Add edges from Start to root steps
    for (const rootStepId of rootSteps) {
      const rootStep = steps[rootStepId];
      edges.push({
        id: `e-start-${rootStepId}`,
        source: 'start',
        target: String(rootStepId),
        animated: rootStep?.status === 'running',
        style: {
          stroke: anyStepStarted ? '#34d399' : 'var(--wf-edge-stroke)',
          strokeWidth: 2.25,
          strokeLinecap: 'round',
          strokeLinejoin: 'round',
        },
      });
    }

    for (const [stepIdStr, step] of stepEntries) {
      const stepId = Number(stepIdStr);
      const inputs = step.inputs || [];

      for (const inputId of inputs) {
        // Skip entry point (0) and the filtered Entry step (handled by Start node)
        if (inputId === 0 || inputId === entryStepIdNum) continue;

        const sourceStep = filteredSteps[inputId];
        if (sourceStep) {
          const edgeStroke = sourceStep.status === 'completed' ? '#10B981'
            : sourceStep.status === 'paused' || step.status === 'paused' ? '#F59E0B'
            : '#9CA3AF';
          edges.push({
            id: `e${inputId}-${stepId}`,
            source: String(inputId),
            target: stepIdStr,
            animated: sourceStep.status === 'running' || step.status === 'running',
            style: {
              stroke: edgeStroke,
              strokeWidth: 2.25,
              strokeLinecap: 'round',
              strokeLinejoin: 'round',
            },
          });
        }
      }
    }

    // Add edges from terminal steps to Finish
    for (const terminalStepId of terminalSteps) {
      const terminalStep = filteredSteps[terminalStepId];
      const terminalStroke = terminalStep?.status === 'completed' ? '#10B981'
        : terminalStep?.status === 'paused' ? '#F59E0B'
        : '#9CA3AF';
      edges.push({
        id: `e-${terminalStepId}-finish`,
        source: String(terminalStepId),
        target: 'finish',
        animated: terminalStep?.status === 'running',
        style: {
          stroke: terminalStroke,
          strokeWidth: 2.25,
          strokeLinecap: 'round',
          strokeLinejoin: 'round',
        },
      });
    }

    return { nodes, edges };
  }, [workflow, selectedStepId, onStepClick]);

  const [nodes, setNodes] = useNodesState<Node>(initialNodes);
  const [edges, setEdges] = useEdgesState<Edge>(initialEdges);

  // Update nodes and edges when workflow state changes
  useEffect(() => {
    setNodes(initialNodes);
    setEdges(initialEdges);
  }, [initialNodes, initialEdges, setNodes, setEdges]);

  const handleNodeClick: NodeMouseHandler = useCallback(
    (_event, node) => {
      if (!onStepClick) return;
      const stepId = Number(node.id);
      if (!isNaN(stepId)) {
        onStepClick(stepId);
      }
    },
    [onStepClick]
  );

  if (!workflow) {
    return (
      <div className="flex items-center justify-center h-96 bg-gray-50 rounded-lg">
        <p className="text-gray-500">No service data available</p>
      </div>
    );
  }

  if (!workflow.steps || Object.keys(workflow.steps).length === 0) {
    return (
      <div className="flex items-center justify-center h-96 bg-gray-50 rounded-lg">
        <p className="text-gray-500">No steps available for this service</p>
      </div>
    );
  }

  return (
    <div className="h-[600px] rounded-2xl border border-gray-200 bg-[var(--wf-dag-canvas)] shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]">
      <ReactFlow
        nodes={nodes}
        edges={edges}
        fitView
        minZoom={0.1}
        attributionPosition="bottom-right"
        nodesDraggable={false}
        nodesConnectable={false}
        elementsSelectable={false}
        onNodeClick={onStepClick ? handleNodeClick : undefined}
      >
        <Controls />
        <Background variant={BackgroundVariant.Lines} gap={24} size={1} lineWidth={1} color="var(--wf-dag-canvas-grid)" />
      </ReactFlow>
    </div>
  );
};

export default DAGViewer;
