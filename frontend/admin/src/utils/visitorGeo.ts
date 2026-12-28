// Simplified outlines and city names from https://github.com/Supeset/China-GeoData (assets/china.LICENSE).
import shapes from '@/assets/china.json'
import cities from '@/assets/cities.json'
import type { AdminUserLoginLog } from '@/api/types'

export const provinces = shapes.filter(s => s.code !== 'JD')
export function province(country: string, code: string, region: string) {
  if (['HK', 'MO', 'TW'].includes(country)) return provinces.find(p => p.code === country)
  if (country !== 'CN') return
  return provinces.find(p => p.code === code || p.en.toLowerCase() === region.toLowerCase())
}
export function localName(p: typeof provinces[number], locale: string) {
  return locale === 'zh-CN' ? p.cn : locale === 'zh-TW' ? p.tw : p.en
}

export function locationLabel(key: string, locale: string) {
  const [country, region_code, region, city] = key.split('|')
  return geoLabel({ country, region_code, region, city }, locale)
}
export function geoLabel(loc: NonNullable<AdminUserLoginLog['location']>, locale: string) {
  const { country = '', region_code = '', region = '', city = '' } = loc
  const p = province(country, region_code, region)
  const nation = /^[A-Z]{2}$/.test(country) ? new Intl.DisplayNames(locale, { type: 'region' }).of(country) : ''
  const cityName = p && locale === 'zh-CN' && Object.prototype.hasOwnProperty.call(cities, city) ? cities[city as keyof typeof cities] : city
  return [...new Set([nation, p ? localName(p, locale) : region || region_code, cityName].filter(Boolean))].join(' · ')
}
