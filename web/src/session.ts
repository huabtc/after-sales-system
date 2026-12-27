import { computed, reactive } from 'vue'
import { api, type FaultCode, type Maker, type Me, type Product } from './api'

interface Catalog {
  makers: Maker[]
  products: Product[]
  fault_codes: FaultCode[]
}

export const session = reactive({
  me: null as Me | null,
  catalog: { makers: [], products: [], fault_codes: [] } as Catalog,
})

export const isMaker = computed(() => session.me?.maker_id != null)

/** Whether to show something. The server decides again on every request. */
export function can(permission: string) {
  return !!session.me?.grants.some((g) => g.permissions.includes(permission) || g.permissions.includes(permission + ':own'))
}

export async function loadCatalog() {
  if (can('order.read')) session.catalog = await api.get<Catalog>('/catalog')
}

export async function loadSession() {
  session.me = await api.get<Me>('/me')
  if (!session.me.must_change_password && !session.me.needs_two_step) await loadCatalog()
}

export const product = (id: number) => session.catalog.products.find((p) => p.id === id)
export const faultCode = (id: number | null) => session.catalog.fault_codes.find((f) => f.id === id)
export const maker = (id: number | null) => session.catalog.makers.find((m) => m.id === id)
