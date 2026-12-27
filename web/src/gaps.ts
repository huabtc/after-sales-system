import type { OrderOldPart, Photo, UsedPart } from './api'

/** Parts put in whose old part is not registered, with how many are open. */
export function unregistered(parts: UsedPart[], old: OrderOldPart[]) {
  const open = new Map<number, UsedPart>()
  for (const p of parts) {
    if (p.kind === 'part') open.set(p.part_id, { ...p, quantity: p.quantity + (open.get(p.part_id)?.quantity ?? 0) })
  }
  for (const o of old) {
    const p = open.get(o.part_id)
    if (p) p.quantity -= o.quantity
  }
  return [...open.values()].filter((p) => p.quantity > 0)
}

/** What is missing before inspection once the record is complete. The server checks again. */
export function gapAfterRecord(photos: Photo[], parts: UsedPart[], old: OrderOldPart[]) {
  if (!photos.some((p) => p.stage === 'before')) return 'needs_before_photo'
  if (!photos.some((p) => p.stage === 'after')) return 'needs_after_photo'
  return unregistered(parts, old).length ? 'needs_old_parts' : ''
}
