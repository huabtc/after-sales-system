export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly field = '',
  ) {
    super(code)
  }
}

let onSignedOut = () => {}
export function whenSignedOut(fn: () => void) {
  onSignedOut = fn
}

async function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  const form = body instanceof FormData
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      headers: body && !form ? { 'Content-Type': 'application/json' } : {},
      body: form ? body : body ? JSON.stringify(body) : undefined,
    })
  } catch {
    throw new ApiError(0, 'offline')
  }
  if (res.ok) return res.status === 204 ? (undefined as T) : res.json()
  const e = await res.json().catch(() => ({ code: 'internal' }))
  if (res.status === 401 && path !== '/login') onSignedOut()
  throw new ApiError(res.status, e.code, e.field)
}

export const api = {
  get: <T>(path: string) => send<T>('GET', path),
  post: <T = void>(path: string, body?: unknown) => send<T>('POST', path, body),
  put: <T = void>(path: string, body?: unknown) => send<T>('PUT', path, body),
}

export interface Page<T> {
  items: T[]
  total: number
}
export const PAGE_SIZE = 50

export interface Me {
  id: number
  name: string
  login: string
  maker_id: number | null
  must_change_password: boolean
  two_step: boolean
  needs_two_step: boolean
  grants: { org_id: number | null; role: string; permissions: string[] }[]
}
export interface Maker {
  id: number
  name: string
  name_en: string
  active: boolean
}
export interface Product {
  id: number
  maker_id: number
  code: string
  name: string
  name_en: string
  default_mode: 'onsite' | 'mail'
  has_serial: boolean
  warranty_months: number
  active: boolean
}
export interface FaultCode {
  id: number
  product_id: number
  code: string
  name: string
  name_en: string
  active: boolean
}
export interface Unit {
  id: number
  parent_id: number | null
  path: number[]
  kind: string
  name: string
  name_en: string
  country: string | null
  timezone: string | null
  active: boolean
}
export interface Customer {
  name: string
  phone: string
  email: string
  address: string
}
export interface Order {
  id: number
  number: string
  org_id: number
  org_name: string
  product_id: number
  serial: string
  purchase_date: string
  purchase_order: string
  mode: 'onsite' | 'mail'
  cover: string
  warranty_until: string
  status: string
  outcome: string | null
  fault: string
  technician_id: number | null
  technician: string | null
  quote_amount: number | null
  quote_currency: string | null
  inbound_tracking: string
  outbound_tracking: string
  version: number
  created_at: string
  customer: Customer | null
}
export interface Photo {
  id: number
  stage: string
  caption: string
}
export interface RepairRecord {
  machine_code: string
  fault_code_id: number | null
  checks: string
  cause: string
  action: string
  minutes: number | null
}
export interface OrderDetail {
  order: Order
  record: RepairRecord | null
  parts: UsedPart[]
  old_parts: OrderOldPart[]
  photos: Photo[]
  events: { at: string; user: string | null; action: string; from: string | null; to: string | null; note: string }[]
  actions: string[]
  next_to: string
  blocked: string
  return_number: string | null
}
export interface ReturnRequest {
  id: number
  number: string
  org_id: number
  org_name: string
  product_id: number
  order_id: number | null
  order_number: string | null
  serial: string
  reason: string
  resolution: string
  description: string
  tracking: string
  status: string
  decision_note: string
  version: number
  by_maker: boolean
  created_at: string
  actions: string[]
}
export interface ParcelItem {
  id: number
  product_id: number
  maker: string
  serial: string
  return_number: string | null
  order_id: number | null
  order_number: string | null
  description: string
  blocked: string
  problems: string[] | null
  found_serial: string
  note: string
  resolution: string | null
}
export interface Parcel {
  id: number
  number: string | null
  org_id: number
  org_name: string
  tracking: string
  carrier: string
  status: string
  forward_to: string | null
  extra: string
  note: string
  station: string | null
  printed: boolean
  version: number
  arrived_at: string
  items: ParcelItem[]
  claims: { id: number; maker: string; return_number: string; product_id: number; serial: string; description: string; note: string; status: string; answer: string }[]
  photos: number[]
  actions: string[]
}
export interface Station {
  id: number
  name: string
  org_name: string
  person: string
  active: boolean
  last_seen: string | null
}
export interface RepairCase extends RepairRecord {
  order_id: number
  number: string
  product_id: number
  status: string
  note: string
  fault: string
  closed_at: string
  parts: UsedPart[]
  photos: Photo[]
}
export interface Role {
  id: number
  code: string
  name: string
  name_en: string
  kind: 'staff' | 'maker'
}
export interface User {
  id: number
  login: string
  name: string
  maker_id: number | null
  active: boolean
  two_step: boolean
  assignments: { role_id: number; org_id: number | null }[]
}

export interface UsedPart {
  part_id: number
  code: string
  name: string
  name_en: string
  unit: string
  org_id: number
  org_name: string
  condition: 'new' | 'refurb'
  quantity: number
  kind: 'part' | 'consumable'
}
export interface AvailablePart extends Omit<UsedPart, 'kind'> {
  fits: boolean
}
export interface Part {
  id: number
  code: string
  name: string
  name_en: string
  kind: 'part' | 'consumable'
  unit: string
  active: boolean
  products: number[]
}
export interface StockItem extends Omit<Part, 'id' | 'active' | 'products'> {
  org_id: number
  org_name: string
  part_id: number
  condition: 'new' | 'refurb'
  quantity: number
  minimum: number
  low: boolean
}
export interface StockMove {
  id: number
  at: string
  kind: string
  org_name: string
  code: string
  name: string
  name_en: string
  condition: 'new' | 'refurb'
  quantity: number
  balance: number
  order_id: number | null
  reference: string | null
  unit_cost: number | null
  currency: string | null
  supplier: string
  note: string
  user: string
}
export interface StockCount {
  id: number
  number: string
  org_name: string
  status: string
  note: string
  created_by: string
  created_at: string
  reviewer: string | null
  mine: boolean
  lines: { part_id: number; code: string; name: string; name_en: string; condition: 'new' | 'refurb'; recorded: number; counted: number }[]
}
export interface ImportResult {
  rows: number
  saved: boolean
  problems: { line: number; field: string; code: string }[]
  more: boolean
}
export interface Place {
  id: number
  name: string
  name_en: string
  kind: string
  currency: string | null
}
export interface OrderOldPart {
  id: number
  number: string
  part_id: number
  code: string
  name: string
  name_en: string
  quantity: number
  status: string
  note: string
}
export interface OldPart extends Omit<OrderOldPart, 'part_id'> {
  org_name: string
  order_id: number
  order_number: string
  unit: string
  created_at: string
  actions: string[]
}
export interface Scrap {
  id: number
  number: string
  org_name: string
  source: string
  code: string | null
  name: string
  name_en: string
  serial: string | null
  condition: 'new' | 'refurb' | null
  quantity: number
  order_id: number | null
  order_number: string | null
  reason: string
  loss: number | null
  currency: string | null
  status: string
  review_note: string
  disposal: string
  created_by: string
  reviewer: string | null
  mine: boolean
  created_at: string
  photos: number[]
}
