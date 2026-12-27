import { createRouter, createWebHistory } from 'vue-router'
import { loadSession, session } from './session'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', component: () => import('./pages/Login.vue') },
    { path: '/password', component: () => import('./pages/Password.vue') },
    { path: '/two-step', component: () => import('./pages/TwoStep.vue') },
    { path: '/', component: () => import('./pages/Dashboard.vue') },
    { path: '/orders', component: () => import('./pages/Orders.vue') },
    { path: '/orders/new', component: () => import('./pages/OrderNew.vue') },
    { path: '/orders/:id(\\d+)', component: () => import('./pages/OrderDetail.vue') },
    { path: '/returns', component: () => import('./pages/Returns.vue') },
    { path: '/parcels', component: () => import('./pages/Parcels.vue') },
    { path: '/stations', component: () => import('./pages/Stations.vue') },
    { path: '/cases', component: () => import('./pages/Cases.vue') },
    { path: '/stock', component: () => import('./pages/Stock.vue') },
    { path: '/stock/moves', component: () => import('./pages/Moves.vue') },
    { path: '/stock/counts', component: () => import('./pages/Counts.vue') },
    { path: '/old-parts', component: () => import('./pages/OldParts.vue') },
    { path: '/scraps', component: () => import('./pages/Scraps.vue') },
    { path: '/parts', component: () => import('./pages/Parts.vue') },
    { path: '/imports', component: () => import('./pages/Import.vue') },
    { path: '/orgs', component: () => import('./pages/Orgs.vue') },
    { path: '/users', component: () => import('./pages/Users.vue') },
    { path: '/catalog', component: () => import('./pages/Catalog.vue') },
    { path: '/:rest(.*)', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  if (to.path === '/login') return true
  if (!session.me) {
    try {
      await loadSession()
    } catch {
      return '/login'
    }
  }
  if (session.me?.must_change_password && to.path !== '/password') return '/password'
  if (!session.me?.must_change_password && session.me?.needs_two_step && to.path !== '/two-step') return '/two-step'
  return true
})
