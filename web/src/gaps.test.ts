import { expect, test } from 'vitest'
import type { OrderOldPart, Photo, UsedPart } from './api'
import { gapAfterRecord, unregistered } from './gaps'

const used = (part_id: number, quantity: number, kind = 'part') => ({ part_id, quantity, kind }) as UsedPart
const old = (part_id: number, quantity: number) => ({ part_id, quantity }) as OrderOldPart
const photos = [{ stage: 'before' }, { stage: 'after' }] as Photo[]

test('counts a part from several places together and ignores consumables', () => {
  const open = unregistered([used(1, 1), used(1, 2), used(2, 1), used(3, 5, 'consumable')], [old(1, 2), old(2, 1)])
  expect(open.map((p) => [p.part_id, p.quantity])).toEqual([[1, 1]])
})

test('names the first thing missing', () => {
  expect(gapAfterRecord([], [], [])).toBe('needs_before_photo')
  expect(gapAfterRecord(photos.slice(0, 1), [], [])).toBe('needs_after_photo')
  expect(gapAfterRecord(photos, [used(1, 1)], [])).toBe('needs_old_parts')
  expect(gapAfterRecord(photos, [used(1, 1)], [old(1, 1)])).toBe('')
})
