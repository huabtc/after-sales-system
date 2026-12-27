import { createApp } from 'vue'
import App from './App.vue'
import { whenSignedOut } from './api'
import { i18n, setLocale } from './i18n'
import { router } from './router'
import { session } from './session'
import './style.css'

whenSignedOut(() => {
  session.me = null
  void router.push('/login')
})
setLocale(i18n.global.locale.value)
createApp(App).use(i18n).use(router).mount('#app')
