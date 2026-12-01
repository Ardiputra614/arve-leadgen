// Utilitas bersama: router kecil berbasis History API, klien API, format, dan komponen UI dasar.
import { useCallback, useEffect, useState, type ReactNode } from 'react'

// ---------- router ----------
const listeners = new Set<() => void>()
export function navigate(to: string, replace = false) {
  if (replace) history.replaceState(null, '', to)
  else history.pushState(null, '', to)
  window.scrollTo(0, 0)
  listeners.forEach((l) => l())
}
window.addEventListener('popstate', () => listeners.forEach((l) => l()))

export function useLocation() {
  const [loc, setLoc] = useState({ path: location.pathname, search: location.search })
  useEffect(() => {
    const l = () => setLoc({ path: location.pathname, search: location.search })
    listeners.add(l)
    return () => void listeners.delete(l)
  }, [])
  return loc
}

export function Link({ to, className, children }: { to: string; className?: string; children: ReactNode }) {
  return (
    <a href={to} className={className} onClick={(e) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
      e.preventDefault()
      navigate(to)
    }}>{children}</a>
  )
}

// ---------- API ----------
export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message) }
}

export async function api<T = any>(path: string, opts: { method?: string; body?: unknown; headers?: Record<string, string> } = {}): Promise<T> {
  const res = await fetch(path, {
    method: opts.method ?? 'GET',
    credentials: 'same-origin',
    headers: { ...(opts.body !== undefined ? { 'Content-Type': 'application/json' } : {}), ...opts.headers },
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    if (res.status === 401 && path.startsWith('/api/v1/admin') && !path.endsWith('/login')) navigate('/admin/masuk', true)
    throw new ApiError(res.status, data.error ?? 'Terjadi kesalahan. Coba lagi.')
  }
  return data as T
}

/** useApi memuat data dan menyediakan reload; error ditampilkan oleh pemanggil. */
export function useApi<T>(path: string | null) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const load = useCallback(async () => {
    if (!path) return
    setLoading(true)
    setError('')
    try { setData(await api<T>(path)) } catch (e) { setError((e as Error).message) } finally { setLoading(false) }
  }, [path])
  useEffect(() => { void load() }, [load])
  return { data, error, loading, reload: load, setData }
}

// ---------- format ----------
export const rupiah = (n: number | null | undefined) => 'Rp' + Number(n ?? 0).toLocaleString('id-ID')
export function tanggal(v: string | null | undefined, withTime = false) {
  if (!v) return '–'
  const d = new Date(v)
  return d.toLocaleString('id-ID', { day: 'numeric', month: 'short', year: 'numeric', ...(withTime ? { hour: '2-digit', minute: '2-digit' } : {}) })
}

// ---------- status ----------
type Tone = 'green' | 'yellow' | 'red' | 'blue' | 'gray'
const STATUS: Record<string, [string, Tone]> = {
  awaiting_payment: ['Menunggu bayar', 'yellow'], needs_review: ['Ditahan', 'red'], paid: ['Lunas', 'green'],
  expired: ['Kedaluwarsa', 'gray'], cancelled: ['Dibatalkan', 'gray'], refunded: ['Refund', 'blue'], review_required: ['Perlu review', 'red'],
  pending: ['Pending', 'yellow'], failed: ['Gagal', 'red'],
  running: ['Riset berjalan', 'blue'], awaiting_delivery: ['Siap dikirim', 'green'], delivered: ['Terkirim', 'gray'], paused: ['Dijeda', 'red'],
  queued: ['Antre', 'gray'], done: ['Selesai', 'green'], timed_out: ['Timeout', 'yellow'],
  approved: ['Approved', 'green'], rejected: ['Ditolak', 'red'],
  calibration: ['Kalibrasi', 'yellow'], semi: ['Semi-otonom', 'blue'], autonomous: ['Otonom', 'green'],
}
const TONE: Record<Tone, string> = {
  green: 'bg-green-100 text-green-800', yellow: 'bg-amber-100 text-amber-900', red: 'bg-red-100 text-red-800',
  blue: 'bg-blue-100 text-blue-800', gray: 'bg-gray-100 text-gray-700',
}
export function Badge({ status, children, tone }: { status?: string; children?: ReactNode; tone?: Tone }) {
  const [label, t] = status ? STATUS[status] ?? [status, 'gray'] : ['', tone ?? 'gray']
  return <span className={`inline-flex items-center whitespace-nowrap rounded-full px-2.5 py-0.5 text-xs font-semibold ${TONE[tone ?? t]}`}>{children ?? label}</span>
}

// ---------- komponen dasar ----------
export function Button({ children, onClick, variant = 'secondary', type = 'button', disabled, className = '' }: {
  children: ReactNode; onClick?: () => void; variant?: 'primary' | 'secondary' | 'danger' | 'success'; type?: 'button' | 'submit'; disabled?: boolean; className?: string
}) {
  const v = {
    primary: 'bg-brand-600 text-white border-brand-600 hover:bg-brand-700',
    secondary: 'bg-white text-gray-900 border-gray-300 hover:bg-gray-50',
    danger: 'bg-white text-red-700 border-red-300 hover:bg-red-50',
    success: 'bg-green-700 text-white border-green-700 hover:bg-green-800',
  }[variant]
  return (
    <button type={type} onClick={onClick} disabled={disabled}
      className={`inline-flex min-h-10 items-center justify-center gap-2 rounded-lg border px-4 text-sm font-semibold disabled:cursor-not-allowed disabled:opacity-50 ${v} ${className}`}>
      {children}
    </button>
  )
}

export function Card({ children, className = '' }: { children: ReactNode; className?: string }) {
  return <section className={`rounded-xl border border-gray-200 bg-white ${className}`}>{children}</section>
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-sm font-semibold text-gray-700">
      {label}
      {children}
      {hint && <span className="text-xs font-normal text-gray-600">{hint}</span>}
    </label>
  )
}

export const inputCls = 'min-h-10 w-full rounded-lg border border-gray-300 bg-white px-3 py-2 text-sm font-normal text-gray-900'

export function Loading() {
  return (
    <div className="flex flex-col gap-3 p-4" aria-label="Memuat data">
      <div className="h-4 w-1/3 animate-pulse rounded bg-gray-200" />
      <div className="h-10 animate-pulse rounded bg-gray-100" />
      <div className="h-10 animate-pulse rounded bg-gray-100" />
    </div>
  )
}

export function ErrorBox({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="flex flex-col gap-2 rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-900">
      <span>{message}</span>
      {onRetry && <Button onClick={onRetry} className="self-start">Coba lagi</Button>}
    </div>
  )
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-2 px-4 py-10 text-center">
      <div className="text-sm font-semibold">{title}</div>
      {children && <div className="max-w-sm text-sm text-gray-600">{children}</div>}
    </div>
  )
}

/** Confirm menampilkan dialog konfirmasi sebelum aksi penting. */
export function Confirm({ open, title, children, confirmLabel, danger, busy, onConfirm, onCancel }: {
  open: boolean; title: string; children?: ReactNode; confirmLabel: string; danger?: boolean; busy?: boolean; onConfirm: () => void; onCancel: () => void
}) {
  if (!open) return null
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-gray-900/40 p-4" onClick={onCancel}>
      <div role="alertdialog" aria-modal="true" aria-label={title} className="flex w-full max-w-md flex-col gap-3 rounded-xl bg-white p-5 shadow-xl" onClick={(e) => e.stopPropagation()}>
        <div className="text-base font-bold">{title}</div>
        {children && <div className="text-sm leading-relaxed text-gray-700">{children}</div>}
        <div className="mt-2 flex justify-end gap-2">
          <Button onClick={onCancel} disabled={busy}>Batal</Button>
          <Button variant={danger ? 'danger' : 'primary'} onClick={onConfirm} disabled={busy}>{busy ? 'Memproses…' : confirmLabel}</Button>
        </div>
      </div>
    </div>
  )
}

/** useAction menjalankan aksi async dengan status sibuk dan pesan hasil. */
export function useAction() {
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const run = useCallback(async (fn: () => Promise<unknown>, success?: string) => {
    setBusy(true)
    setMsg(null)
    try {
      await fn()
      if (success) setMsg({ ok: true, text: success })
      return true
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message })
      return false
    } finally { setBusy(false) }
  }, [])
  return { busy, msg, setMsg, run }
}

export function Notice({ msg }: { msg: { ok: boolean; text: string } | null }) {
  if (!msg) return null
  return <div role="status" className={`rounded-lg px-3 py-2 text-sm ${msg.ok ? 'bg-green-50 text-green-900' : 'bg-red-50 text-red-900'}`}>{msg.text}</div>
}
