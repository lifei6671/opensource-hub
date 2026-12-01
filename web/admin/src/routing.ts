import { useCallback } from 'react'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router'

export type Section = 'software' | 'categories' | 'tags' | 'articles' | 'media' | 'collections' | 'alternatives' | 'statistics' | 'runtime' | 'sources' | 'settings'
export type Selection = number | 'new' | null
export const sections: Record<Section, string> = { software: 'apps', categories: 'categories', tags: 'tags', articles: 'articles', media: 'media', collections: 'collections', alternatives: 'alternatives', statistics: 'statistics', runtime: 'runtime', sources: 'sources', settings:'settings' }
export function positiveID(value: string | null | undefined) { return value && /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value) : null }
export function sectionPath(section: Section) { return `/admin/${sections[section]}` }
export function useAdminRoute() {
  const { section: matchedResource, id } = useParams()
  const location = useLocation()
  const resource = location.pathname.split('/')[2] ?? matchedResource
  const section = (Object.keys(sections) as Section[]).find(key => sections[key] === resource)
  const tail = location.pathname.replace(/\/$/, '').split('/').slice(3)
  const selection: Selection = tail[0] === 'new' ? 'new' : positiveID(id)
  const valid = Boolean(section) && (section === 'sources' ? tail.length === 0 || /^files\/[1-9]\d*\/edit$/.test(tail.join('/')) || /^providers\/(?:new|[1-9]\d*\/edit)$/.test(tail.join('/')) || /^assets\/[1-9]\d*\/sources\/(?:new|[1-9]\d*\/edit)$/.test(tail.join('/')) : tail.length === 0 || (!['statistics', 'runtime', 'settings'].includes(resource ?? '') && (tail.length === 1 && selection === 'new' && section !== 'media' || tail.length === 2 && tail[1] === 'edit' && typeof selection === 'number')))
  return { section: section ?? 'software', selection, valid }
}
export function useAdminQuery() {
  const [params, setParams] = useSearchParams()
  const update = useCallback((patch: Record<string, string | number | null>, replace = false) => {
    setParams(current => { const next = new URLSearchParams(current); for (const [key, value] of Object.entries(patch)) { if (value === null || value === '' || value === 1 && key.endsWith('page')) next.delete(key); else next.set(key, String(value)) } return next }, { replace })
  }, [setParams])
  return { params, update }
}
export function useURLPage(key = 'page') {
  const { params, update } = useAdminQuery()
  const page = Math.min(100000, positiveID(params.get(key)) ?? 1)
  const setPage = (value: number | ((previous: number) => number)) => update({ [key]: typeof value === 'function' ? value(page) : value })
  return [page, setPage] as const
}
export function useRecordRoute() {
  const { selection } = useAdminRoute()
  const location = useLocation(), navigate = useNavigate()
  const base = location.pathname.split('/').slice(0, 3).join('/')
  const choose = useCallback((id: Selection, replace = false) => navigate({ pathname: `${base}${id === null ? '' : id === 'new' ? '/new' : `/${id}/edit`}`, search: location.search }, { replace }), [base, location.search, navigate])
  return { selection, choose }
}
