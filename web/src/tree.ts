import type { Unit } from './api'

export interface TreeNode {
  unit: Unit
  depth: number
}

/** Lists units parents first. A unit whose parent is not visible starts at the left. */
export function treeOf(units: Unit[]): TreeNode[] {
  const ids = new Set(units.map((u) => u.id))
  const below = new Map<number, Unit[]>()
  for (const u of units) {
    const parent = u.parent_id !== null && ids.has(u.parent_id) ? u.parent_id : 0
    below.set(parent, [...(below.get(parent) ?? []), u])
  }
  const out: TreeNode[] = []
  const walk = (parent: number, depth: number) => {
    for (const unit of below.get(parent) ?? []) {
      out.push({ unit, depth })
      walk(unit.id, depth + 1)
    }
  }
  walk(0, 0)
  return out
}
