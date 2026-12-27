<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api } from './api'
import { setLocale } from './i18n'
import { can, isMaker, maker, session } from './session'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const shown = ref(false)
watch(() => route.path, () => (shown.value = false))

const menu = computed(() =>
  [
    { title: '', items: [{ to: '/', key: 'dashboard', ok: can('order.read') }] },
    {
      title: 'service',
      items: [
        { to: '/orders', key: 'orders', ok: can('order.read') },
        { to: '/orders/new', key: 'orderNew', ok: can('order.create') },
      ],
    },
    {
      title: 'returnsGroup',
      items: [
        { to: '/returns', key: 'returns', ok: can('return.read') },
        { to: '/parcels', key: 'parcels', ok: can('return.read') },
      ],
    },
    {
      title: 'stockGroup',
      items: [
        { to: '/stock', key: 'stock', ok: can('stock.read') },
        { to: '/stock/moves', key: 'moves', ok: can('stock.read') },
        { to: '/stock/counts', key: 'counts', ok: can('stock.manage') },
        { to: '/old-parts', key: 'oldParts', ok: can('stock.manage') },
        { to: '/scraps', key: 'scraps', ok: can('stock.manage') },
        { to: '/parts', key: 'parts', ok: can('stock.read') },
      ],
    },
    { title: 'knowledge', items: [{ to: '/cases', key: 'cases', ok: can('order.read') }] },
    {
      title: 'settings',
      items: [
        { to: '/orgs', key: 'orgs', ok: can('org.manage') },
        { to: '/users', key: 'users', ok: can('user.manage') || can('maker.manage') },
        { to: '/stations', key: 'stations', ok: can('user.manage') },
        { to: '/catalog', key: 'catalog', ok: can('catalog.manage') || can('maker.manage') },
        { to: '/imports', key: 'imports', ok: can('data.import') },
      ],
    },
  ]
    .map((g) => ({ ...g, items: g.items.filter((i) => i.ok) }))
    .filter((g) => g.items.length),
)
const framed = computed(() => session.me && !session.me.must_change_password && !session.me.needs_two_step && route.path !== '/login')

async function signOut() {
  await api.post('/logout')
  session.me = null
  await router.push('/login')
}
</script>

<template>
  <div v-if="framed" class="frame">
    <button class="burger" :aria-expanded="shown" @click="shown = !shown">{{ t('menu.toggle') }}</button>
    <nav :class="{ shown }" :aria-label="t('app')">
      <strong>{{ t('app') }}</strong>
      <div v-for="g in menu" :key="g.title">
        <h2 v-if="g.title">{{ t('menu.' + g.title) }}</h2>
        <RouterLink v-for="i in g.items" :key="i.to" :to="i.to">{{ t('menu.' + i.key) }}</RouterLink>
      </div>
    </nav>
    <div class="body">
      <header>
        <span>{{ session.me?.name }}<template v-if="isMaker"> · {{ maker(session.me!.maker_id)?.name }}</template></span>
        <RouterLink to="/password">{{ t('password_.title') }}</RouterLink>
        <RouterLink to="/two-step">{{ t('twoStep.title') }}</RouterLink>
        <button @click="setLocale(locale === 'zh' ? 'en' : 'zh')">{{ t('switch') }}</button>
        <button @click="signOut">{{ t('logout') }}</button>
      </header>
      <main>
        <p v-if="isMaker" class="note">{{ t('maker.note') }}</p>
        <RouterView :key="route.path" />
      </main>
    </div>
  </div>
  <main v-else class="alone">
    <RouterView />
    <button class="link" @click="setLocale(locale === 'zh' ? 'en' : 'zh')">{{ t('switch') }}</button>
  </main>
</template>

<style scoped>
.frame { display: grid; grid-template-columns: 232px minmax(0, 1fr); min-height: 100vh; }
nav { background: var(--nav); color: #e6efec; padding: 20px 12px; }
nav strong { display: block; padding: 0 12px 14px; font-size: 18px; }
nav h2 { margin: 16px 0 4px; padding: 0 12px; font-size: 13px; font-weight: 600; color: #a9c2bc; }
nav a { display: flex; align-items: center; min-height: 44px; padding: 0 12px; border-radius: 6px; color: #e6efec; text-decoration: none; }
nav a:hover { background: #1d4441; }
nav a.router-link-exact-active { background: #e6efec; color: var(--nav); font-weight: 700; }
header { display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: 14px; padding: 10px 24px; background: #fff; border-bottom: 1px solid var(--line); }
.body > main { padding: 24px; max-width: 1400px; }
.burger { display: none; }
.alone { max-width: 420px; margin: 10vh auto; padding: 0 20px; display: grid; gap: 16px; justify-items: start; }
.alone > :first-child { width: 100%; }
@media (max-width: 800px) {
  .frame { display: block; }
  .burger { display: flex; width: 100%; border-radius: 0; }
  nav { display: none; }
  nav.shown { display: block; }
  .body > main { padding: 16px; }
}
</style>
