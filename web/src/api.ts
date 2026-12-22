import type {
  Comparison,
  HistorySummary,
  Report,
  Settings,
} from './types'

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(url, init)
  let data: unknown = null
  try {
    data = await resp.json()
  } catch {
    data = null
  }
  if (!resp.ok) {
    const msg =
      data && typeof data === 'object' && 'error' in data
        ? String((data as { error: unknown }).error)
        : `请求失败（HTTP ${resp.status}）`
    throw new Error(msg)
  }
  return data as T
}

export function getSettings(): Promise<Settings> {
  return request<Settings>('/api/settings')
}

export function saveSettings(s: Settings): Promise<Settings> {
  return request<Settings>('/api/settings', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(s),
  })
}

export function startCheck(payload: {
  upload?: boolean
  duration_seconds?: number
  connections?: number
  public_info?: boolean
}): Promise<{ id: string }> {
  return request<{ id: string }>('/api/check', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
}

export function cancelCheck(id: string): Promise<{ id: string; cancelled: boolean }> {
  return request<{ id: string; cancelled: boolean }>(`/api/check/${encodeURIComponent(id)}/cancel`, {
    method: 'POST',
  })
}

export function getHistory(): Promise<{ items: HistorySummary[] }> {
  return request<{ items: HistorySummary[] }>('/api/history')
}

export function getReport(id: string): Promise<Report> {
  return request<Report>(`/api/history/${encodeURIComponent(id)}`)
}

export function getLatestReport(): Promise<Report> {
  return request<Report>('/api/history/latest')
}

export function deleteReport(id: string): Promise<{ deleted: string }> {
  return request<{ deleted: string }>(`/api/history/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export function compareReports(a: string, b: string): Promise<Comparison> {
  return request<Comparison>(
    `/api/compare?a=${encodeURIComponent(a)}&b=${encodeURIComponent(b)}`,
  )
}

export function reportDownloadURL(id: string, format: 'json' | 'md' | 'html'): string {
  return `/api/report/${encodeURIComponent(id)}?format=${format}`
}
