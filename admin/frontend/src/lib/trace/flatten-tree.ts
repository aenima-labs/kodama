/**
 * Ported from Langfuse (MIT), `web/src/features/traces/fns/flattenTree.ts` at
 * v4.36.0. Copyright 2023-2026 ClickHouse, Inc.
 *
 * Adapted: nodes sort on `startOffsetNs` (a number) rather than `startTime`
 * (a `Date`), because `Date` has millisecond resolution and Kodama spans are
 * microseconds wide.
 *
 * Converts the hierarchical tree into a flat list for row rendering, tracking
 * depth, tree lines, and sibling relationships for the indent guides.
 */

export interface FlatNode<T> {
  node: T;
  depth: number;
  /** Which ancestor levels still have a vertical line below them */
  treeLines: boolean[];
  isLastSibling: boolean;
}

/**
 * Flattens the tree into a list, respecting collapsed state: a collapsed node
 * does not contribute its children.
 *
 * Uses an explicit stack instead of recursion to avoid stack overflow on deeply
 * nested trees.
 */
export function flattenTree<
  T extends { id: string; children: T[]; startOffsetNs?: number },
>(roots: T[], collapsedNodes: Set<string>): FlatNode<T>[] {
  if (roots.length === 0) {
    return [];
  }

  const flatList: FlatNode<T>[] = [];

  const sortedRoots = [...roots].sort(
    (a, b) => (a.startOffsetNs ?? 0) - (b.startOffsetNs ?? 0),
  );

  const stack: Array<{
    node: T;
    depth: number;
    treeLines: boolean[];
    isLastSibling: boolean;
  }> = [];

  for (let i = sortedRoots.length - 1; i >= 0; i--) {
    stack.push({
      node: sortedRoots[i]!,
      depth: 0,
      treeLines: [],
      isLastSibling: i === sortedRoots.length - 1,
    });
  }

  while (stack.length > 0) {
    const current = stack.pop()!;

    flatList.push({
      node: current.node,
      depth: current.depth,
      treeLines: current.treeLines,
      isLastSibling: current.isLastSibling,
    });

    if (current.node.children.length > 0 && !collapsedNodes.has(current.node.id)) {
      const sortedChildren = [...current.node.children].sort(
        (a, b) => (a.startOffsetNs ?? 0) - (b.startOffsetNs ?? 0),
      );

      for (let i = sortedChildren.length - 1; i >= 0; i--) {
        const child = sortedChildren[i]!;
        const isChildLast = i === sortedChildren.length - 1;

        stack.push({
          node: child,
          depth: current.depth + 1,
          treeLines: [...current.treeLines, !isChildLast],
          isLastSibling: isChildLast,
        });
      }
    }
  }

  return flatList;
}
