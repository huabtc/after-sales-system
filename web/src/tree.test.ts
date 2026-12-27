import { expect, test } from 'vitest'
import type { Unit } from './api'
import { treeOf } from './tree'

const unit = (id: number, parent_id: number | null) => ({ id, parent_id }) as Unit

test('parents come first at any depth', () => {
  const nodes = treeOf([unit(3, 2), unit(1, null), unit(4, 1), unit(2, 1)])
  expect(nodes.map((n) => [n.unit.id, n.depth])).toEqual([[1, 0], [4, 1], [2, 1], [3, 2]])
})

test('a branch starts at the left when its parent is not visible', () => {
  expect(treeOf([unit(8, 7), unit(9, 8)]).map((n) => n.depth)).toEqual([0, 1])
})
