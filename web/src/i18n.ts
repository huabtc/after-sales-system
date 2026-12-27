import { createI18n } from 'vue-i18n'
import { ApiError } from './api'
import en from './locales/en.json'
import zh from './locales/zh.json'

const saved = localStorage.getItem('locale')
const locale = saved === 'zh' || saved === 'en' ? saved : navigator.language.startsWith('zh') ? 'zh' : 'en'
export const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { zh, en } })
const { t, te } = i18n.global

export function setLocale(l: 'zh' | 'en') {
  i18n.global.locale.value = l
  localStorage.setItem('locale', l)
  document.documentElement.lang = l
  document.title = t('app')
}

/** The name in the current language, for records that carry both. */
export function named(x?: { name: string; name_en: string } | null) {
  if (!x) return '-'
  return (i18n.global.locale.value === 'en' && x.name_en) || x.name
}

export function errorText(e: unknown) {
  if (!(e instanceof ApiError)) return t('error.internal')
  const field = 'field.' + e.field.replace('customer.', '')
  return e.field && te(field) ? `${t(field)}: ${codeText(e.code)}` : codeText(e.code)
}
export const codeText = (code: string) => (te('error.' + code) ? t('error.' + code) : t('error.internal'))

const lang = () => (i18n.global.locale.value === 'zh' ? 'zh-CN' : 'en-US')
export const dateTime = (s: string) => new Date(s).toLocaleString(lang(), { dateStyle: 'medium', timeStyle: 'short' })

const digits = (currency: string) => new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions().maximumFractionDigits ?? 2

/** Amounts travel in the smallest unit: cents, or whole yen. */
export function money(amount: number, currency: string) {
  return new Intl.NumberFormat(lang(), { style: 'currency', currency }).format(amount / 10 ** digits(currency))
}
export const toSmallest = (value: number, currency: string) => Math.round(value * 10 ** digits(currency))
export const fromSmallest = (amount: number, currency: string) => amount / 10 ** digits(currency)

const byCountry: Record<string, string> = { US: 'USD', CN: 'CNY', JP: 'JPY', IT: 'EUR' }
export const currencyOf = (orderNumber: string) => byCountry[orderNumber.slice(0, 2)] ?? 'USD'
