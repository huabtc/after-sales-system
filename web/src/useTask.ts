import { ref } from 'vue'
import { ApiError } from './api'
import { errorText } from './i18n'

/** Runs one action at a time and keeps the message to show when it fails. */
export function useTask() {
  const busy = ref(false)
  const error = ref('')
  /** Resolves to true when fn succeeded. onStale runs when someone else changed the record. */
  async function run(fn: () => Promise<unknown>, onStale?: () => Promise<unknown>) {
    if (busy.value) return false
    busy.value = true
    error.value = ''
    try {
      await fn()
      return true
    } catch (e) {
      if (!(e instanceof ApiError)) console.error(e)
      if (e instanceof ApiError && e.code === 'stale') await onStale?.().catch(() => {})
      error.value = errorText(e)
      return false
    } finally {
      busy.value = false
    }
  }
  return { busy, error, run }
}
