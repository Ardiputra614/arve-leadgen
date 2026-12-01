// Dashboard admin: ringkasan + alert, order, campaign, prospek & QC, pengaturan, audit log.
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { api, Badge, Button, Card, Confirm, Empty, ErrorBox, Field, inputCls, Link, Loading, navigate, Notice, rupiah, tanggal, useAction, useApi } from './lib'

type Me = { id: string; email: string; role: string }
const NAV: [string, string][] = [['/admin', 'Ringkasan'], ['/admin/order', 'Order'], ['/admin/campaign', 'Campaign'], ['/admin/prospek', 'Prospek & QC'], ['/admin/pengaturan', 'Pengaturan'], ['/admin/audit', 'Audit log']]

export function AdminLayout({ path, children }: { path: string; children: (me: Me) => ReactNode }) {
  const { data: me, error } = useApi<Me>('/api/v1/admin/me')
  const [open, setOpen] = useState(false)
  if (error) return <div className="p-6"><ErrorBox message={error} /></div>
  if (!me) return <Loading />
  return (
    <div className="flex min-h-screen flex-wrap">
      <nav aria-label="Menu admin" className="flex w-full flex-col gap-1 border-b border-gray-200 bg-white p-3 md:min-h-screen md:w-60 md:border-r md:border-b-0">
        <div className="flex items-center justify-between px-2 py-2">
          <div className="flex items-center gap-2"><span className="flex h-8 w-8 items-center justify-center rounded-lg bg-brand-600 text-sm font-bold text-white">AL</span><span className="font-bold">ARVE Leadgen</span></div>
          <button className="min-h-10 rounded-lg border border-gray-300 px-3 text-sm md:hidden" onClick={() => setOpen(!open)} aria-expanded={open}>Menu</button>
        </div>
        <div className={`${open ? 'flex' : 'hidden'} flex-col gap-1 md:flex`}>
          {NAV.map(([to, label]) => (
            <Link key={to} to={to} className={`rounded-lg px-3 py-2.5 text-sm font-medium ${path === to || (to !== '/admin' && path.startsWith(to)) ? 'bg-brand-50 text-brand-700' : 'text-gray-700 hover:bg-gray-100'}`}>{label}</Link>
          ))}
          <div className="mt-4 border-t border-gray-200 px-3 pt-3 text-sm text-gray-600">
            <div className="font-semibold text-gray-900">{me.email}</div><div>{me.role === 'owner' ? 'Pemilik' : 'Operator'}</div>
            <button className="mt-2 font-semibold text-brand-700" onClick={async () => { await api('/api/v1/admin/logout', { method: 'POST' }).catch(() => {}); navigate('/admin/masuk') }}>Keluar</button>
          </div>
        </div>
      </nav>
      <main className="min-w-0 flex-1 p-4 md:p-8">{children(me)}</main>
    </div>
  )
}

export function Login() {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const { busy, msg, run } = useAction()
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (await run(() => api('/api/v1/admin/login', { method: 'POST', body: { email, password } }))) navigate('/admin')
  }
  return (
    <div className="flex min-h-screen items-center justify-center p-4">
      <form onSubmit={submit} className="flex w-full max-w-sm flex-col gap-4 rounded-xl border border-gray-200 bg-white p-6">
        <h1 className="text-xl font-bold">Masuk ke dashboard</h1>
        <Field label="Email"><input type="email" autoComplete="username" required className={inputCls} value={email} onChange={(e) => setEmail(e.target.value)} /></Field>
        <Field label="Password"><input type="password" autoComplete="current-password" required className={inputCls} value={password} onChange={(e) => setPassword(e.target.value)} /></Field>
        <Notice msg={msg} />
        <Button type="submit" variant="primary" disabled={busy}>{busy ? 'Memproses…' : 'Masuk'}</Button>
      </form>
    </div>
  )
}

function Title({ children, right }: { children: ReactNode; right?: ReactNode }) {
  return <div className="mb-5 flex flex-wrap items-center justify-between gap-3"><h1 className="text-2xl font-bold">{children}</h1>{right}</div>
}

function Table({ head, children, empty }: { head: string[]; children: ReactNode; empty?: boolean }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[640px] border-collapse text-sm">
        <thead><tr>{head.map((h) => <th key={h} className="border-b border-gray-200 bg-gray-50 px-3 py-2.5 text-left text-xs font-semibold whitespace-nowrap text-gray-600">{h}</th>)}</tr></thead>
        <tbody className="[&_td]:border-b [&_td]:border-gray-100 [&_td]:px-3 [&_td]:py-3">{children}</tbody>
      </table>
      {empty && <Empty title="Belum ada data" />}
    </div>
  )
}

const ALERT_LABEL: Record<string, string> = {
  payment_review: 'Pembayaran perlu dicek', brief_review: 'Brief ditahan', job_failed: 'Job agent gagal', quota_not_met: 'Kuota tidak tercapai',
  guarantee_claims: 'Klaim garansi tinggi', prospect_review: 'Prospek sensitif', delivery_approval: 'Siap dikirim (kalibrasi)',
  delivery_failed: 'Pengiriman gagal', email_failed: 'Email gagal', email_not_configured: 'Email belum diatur',
}

function alertLink(a: any): string | null {
  if (!a.ref) return null
  if (String(a.ref).startsWith('LG-')) return `/admin/order/${a.ref}`
  return `/admin/campaign/${a.ref}`
}

export function Overview() {
  const { data, error, loading, reload } = useApi<any>('/api/v1/admin/overview')
  const act = useAction()
  if (loading && !data) return <Loading />
  if (error) return <ErrorBox message={error} onRetry={reload} />
  const d = data
  const kpi: [string, ReactNode, string][] = [
    ['Menunggu bayar', d.orders_awaiting_payment, '/admin/order'], ['Order perlu review', d.orders_review, '/admin/order'],
    ['Lunas bulan ini', d.orders_paid_month, '/admin/order'], ['Pendapatan bulan ini', rupiah(d.revenue_month), '/admin/order'],
    ['Campaign berjalan', d.campaigns_running, '/admin/campaign'], ['Siap dikirim', d.campaigns_awaiting_delivery, '/admin/campaign'],
    ['Prospek ditahan', d.prospects_needs_review, '/admin/prospek?status=needs_review'], ['Lolos QC bulan ini', d.prospects_approved_month, '/admin/prospek'],
  ]
  return (
    <>
      <Title right={<Badge status={d.autonomy_level} />}>Ringkasan</Title>
      {(!d.ipaymu_ready || !d.email_ready) && (
        <div className="mb-4 rounded-lg bg-amber-50 p-3 text-sm text-amber-900">
          {!d.ipaymu_ready && 'iPaymu belum dikonfigurasi: klien belum bisa membayar. '}{!d.email_ready && 'Email belum dikonfigurasi: laporan hanya tersedia di portal.'}
        </div>
      )}
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        {kpi.map(([label, v, to]) => (
          <Link key={label} to={to} className="flex flex-col gap-1 rounded-xl border border-gray-200 bg-white p-4 text-gray-900 hover:border-gray-300">
            <span className="text-xs font-medium text-gray-600">{label}</span><span className="text-2xl font-bold">{v}</span>
          </Link>
        ))}
      </div>
      <div className="mt-6 grid gap-4 lg:grid-cols-3">
        <Card className="p-4 lg:col-span-2">
          <h2 className="mb-3 font-semibold">Perlu tindakan ({d.alerts.length})</h2>
          <Notice msg={act.msg} />
          {d.alerts.length === 0 && <Empty title="Tidak ada yang perlu ditangani">Sistem berjalan sendiri. Notifikasi baru juga dikirim ke Telegram.</Empty>}
          <ul className="flex flex-col gap-2">
            {d.alerts.map((a: any) => (
              <li key={a.id} className="flex flex-col gap-2 rounded-lg border border-gray-200 p-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0">
                  <div className="text-sm font-semibold">{ALERT_LABEL[a.kind] ?? a.kind}</div>
                  <div className="text-sm text-gray-700">{a.message}</div>
                  <div className="text-xs text-gray-600">{tanggal(a.created_at, true)}</div>
                </div>
                <div className="flex shrink-0 gap-2">
                  {alertLink(a) && <Link to={alertLink(a)!} className="inline-flex min-h-10 items-center rounded-lg border border-gray-300 px-3 text-sm font-semibold">Buka</Link>}
                  <Button disabled={act.busy} onClick={() => act.run(async () => { await api(`/api/v1/admin/alerts/${a.id}/resolve`, { method: 'POST' }); reload() })}>Tandai selesai</Button>
                </div>
              </li>
            ))}
          </ul>
        </Card>
        <Card className="flex flex-col gap-2 p-4">
          <h2 className="font-semibold">Status ARVE AGENT</h2>
          {d.running_job ? (
            <div className="text-sm"><Badge status="running" /> <div className="mt-2 text-gray-700">Heartbeat terakhir {tanggal(d.running_job.heartbeat_at, true)}</div></div>
          ) : <div className="text-sm text-gray-700">Tidak ada job berjalan.</div>}
          <div className="text-sm text-gray-700">Job gagal 7 hari: <strong>{d.jobs_failed_7d}</strong></div>
          <div className="text-sm text-gray-700">iPaymu: <strong>{d.ipaymu_ready ? d.ipaymu_mode : 'belum aktif'}</strong></div>
        </Card>
      </div>
    </>
  )
}

export function Orders({ reference }: { reference?: string }) {
  const [status, setStatus] = useState('')
  const list = useApi<{ orders: any[] }>(`/api/v1/admin/orders${status ? `?status=${status}` : ''}`)
  return (
    <>
      <Title>Order</Title>
      {reference && <OrderDetail reference={reference} onChange={list.reload} />}
      <Card>
        <div className="flex flex-wrap gap-2 border-b border-gray-200 p-3">
          {[['', 'Semua'], ['needs_review', 'Ditahan'], ['review_required', 'Perlu review'], ['awaiting_payment', 'Menunggu bayar'], ['paid', 'Lunas'], ['refunded', 'Refund']].map(([k, l]) => (
            <Button key={k} variant={status === k ? 'primary' : 'secondary'} onClick={() => setStatus(k)}>{l}</Button>
          ))}
        </div>
        {list.loading && <Loading />}
        {list.error && <div className="p-3"><ErrorBox message={list.error} onRetry={list.reload} /></div>}
        {list.data && (
          <Table head={['Reference', 'Perusahaan', 'Paket', 'Nominal', 'Status', 'Dibuat']} empty={list.data.orders.length === 0}>
            {list.data.orders.map((o) => (
              <tr key={o.reference} className="cursor-pointer hover:bg-gray-50" onClick={() => navigate(`/admin/order/${o.reference}`)}>
                <td className="font-mono text-xs font-semibold">{o.reference}</td><td>{o.company}<div className="text-xs text-gray-600">{o.email}</div></td>
                <td>{o.package_name}</td><td className="whitespace-nowrap">{rupiah(o.price)}</td><td><Badge status={o.status} /></td><td className="whitespace-nowrap">{tanggal(o.created_at, true)}</td>
              </tr>
            ))}
          </Table>
        )}
      </Card>
    </>
  )
}

function OrderDetail({ reference, onChange }: { reference: string; onChange: () => void }) {
  const { data: o, error, loading, reload } = useApi<any>(`/api/v1/admin/orders/${reference}`)
  const act = useAction()
  const [confirm, setConfirm] = useState<'' | 'approve' | 'cancel' | 'refund'>('')
  const [note, setNote] = useState('')
  const done = () => { setConfirm(''); reload(); onChange() }
  if (loading && !o) return <Loading />
  if (error) return <ErrorBox message={error} />
  return (
    <Card className="mb-5 flex flex-col gap-4 p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-3"><h2 className="font-mono text-lg font-bold">{o.reference}</h2><Badge status={o.status} /></div>
        <button className="text-sm font-semibold text-brand-700" onClick={() => navigate('/admin/order')}>Tutup</button>
      </div>
      <div className="grid gap-4 text-sm md:grid-cols-2">
        <dl className="grid grid-cols-[130px_1fr] gap-x-3 gap-y-1.5">
          <dt className="text-gray-600">Perusahaan</dt><dd>{o.company}</dd>
          <dt className="text-gray-600">Kontak</dt><dd>{o.contact_name} · {o.email}</dd>
          <dt className="text-gray-600">Paket</dt><dd>{o.package_name} · {rupiah(o.price)} · kuota {o.quota}</dd>
          <dt className="text-gray-600">Pembayaran</dt><dd>{o.payment_status ? <Badge status={o.payment_status} /> : '–'} {o.payment_note}</dd>
          <dt className="text-gray-600">ID transaksi</dt><dd className="font-mono text-xs">{o.provider_trx_id ?? '–'}</dd>
          {o.flags?.length > 0 && <><dt className="text-gray-600">Flag brief</dt><dd className="text-red-700">{o.flags.join(', ')}</dd></>}
        </dl>
        <div className="rounded-lg bg-gray-50 p-3">
          <div className="font-semibold">Brief</div>
          <div>{o.brief.product}</div>
          <div className="text-gray-700">Target: {o.brief.business_types?.join(', ')} · {o.brief.cities?.join(', ')}</div>
          {o.brief.icp && <div className="text-gray-700">ICP: {o.brief.icp}</div>}
          {o.brief.exclusions && <div className="text-gray-700">Kecuali: {o.brief.exclusions}</div>}
        </div>
      </div>
      <Notice msg={act.msg} />
      <div className="flex flex-wrap gap-2">
        {o.status === 'needs_review' && <Button variant="primary" onClick={() => setConfirm('approve')}>Loloskan brief</Button>}
        {['awaiting_payment', 'expired', 'review_required'].includes(o.status) && <Button disabled={act.busy} onClick={() => act.run(async () => { const r = await api<any>(`/api/v1/admin/orders/${reference}/recheck`, { method: 'POST' }); reload(); onChange(); return r }, 'Status sudah dicek ke iPaymu.')}>Cek ulang ke iPaymu</Button>}
        {['needs_review', 'awaiting_payment', 'expired', 'review_required'].includes(o.status) && <Button variant="danger" onClick={() => setConfirm('cancel')}>Batalkan order</Button>}
        {['paid', 'review_required'].includes(o.status) && <Button variant="danger" onClick={() => setConfirm('refund')}>Catat refund</Button>}
        {o.campaign_id && <Link to={`/admin/campaign/${o.campaign_id}`} className="inline-flex min-h-10 items-center rounded-lg border border-gray-300 px-4 text-sm font-semibold">Buka campaign</Link>}
      </div>
      <div>
        <h3 className="mb-2 text-sm font-semibold">Log event pembayaran</h3>
        {o.events.length === 0 ? <div className="text-sm text-gray-600">Belum ada event.</div> : (
          <ul className="flex flex-col gap-1 text-sm">{o.events.map((e: any, i: number) => <li key={i} className="flex flex-wrap gap-3"><span className="w-36 text-gray-600">{tanggal(e.received_at, true)}</span><span className="w-20">{e.source}</span><span>{e.outcome}</span></li>)}</ul>
        )}
      </div>
      <Confirm open={confirm === 'approve'} title="Loloskan brief ini?" confirmLabel="Loloskan" busy={act.busy} onCancel={() => setConfirm('')}
        onConfirm={() => act.run(() => api(`/api/v1/admin/orders/${reference}/approve`, { method: 'POST' })).then(done)}>Klien akan bisa membayar dari link portalnya. Pastikan brief tidak meminta data pribadi.</Confirm>
      <Confirm open={confirm === 'cancel'} title="Batalkan order?" confirmLabel="Batalkan" danger busy={act.busy} onCancel={() => setConfirm('')}
        onConfirm={() => act.run(() => api(`/api/v1/admin/orders/${reference}/cancel`, { method: 'POST' })).then(done)}>Pembayaran yang masuk setelah ini akan masuk antrean review.</Confirm>
      <Confirm open={confirm === 'refund'} title="Catat refund" confirmLabel="Catat refund" danger busy={act.busy} onCancel={() => setConfirm('')}
        onConfirm={() => act.run(() => api(`/api/v1/admin/orders/${reference}/refund`, { method: 'POST', body: { note } })).then(done)}>
        <div className="flex flex-col gap-2"><span>Proses refund di dashboard iPaymu dulu, lalu catat di sini. Campaign dijeda.</span>
          <textarea rows={2} className={inputCls} value={note} onChange={(e) => setNote(e.target.value)} placeholder="Contoh: refund pro-rata 18 prospek, diproses 2 Des" /></div>
      </Confirm>
    </Card>
  )
}

export function Campaigns({ id }: { id?: string }) {
  const list = useApi<{ campaigns: any[] }>('/api/v1/admin/campaigns')
  return (
    <>
      <Title>Campaign</Title>
      {id && <CampaignDetail id={id} onChange={list.reload} />}
      <Card>
        {list.loading && <Loading />}
        {list.error && <div className="p-3"><ErrorBox message={list.error} onRetry={list.reload} /></div>}
        {list.data && (
          <Table head={['Klien', 'Order', 'Kota', 'Approved / kuota', 'Status', 'Deadline']} empty={list.data.campaigns.length === 0}>
            {list.data.campaigns.map((c) => (
              <tr key={c.id} className="cursor-pointer hover:bg-gray-50" onClick={() => navigate(`/admin/campaign/${c.id}`)}>
                <td className="font-semibold">{c.company}</td><td className="font-mono text-xs">{c.reference}</td><td>{c.cities?.join(', ')}</td>
                <td>{c.approved + c.delivered} / {c.quota}{c.needs_review > 0 && <span className="ml-2"><Badge tone="red">{c.needs_review} ditahan</Badge></span>}</td>
                <td><Badge status={c.status} /></td><td className="whitespace-nowrap">{tanggal(c.deadline)}</td>
              </tr>
            ))}
          </Table>
        )}
      </Card>
    </>
  )
}

function CampaignDetail({ id, onChange }: { id: string; onChange: () => void }) {
  const { data: c, error, loading, reload } = useApi<any>(`/api/v1/admin/campaigns/${id}`)
  const act = useAction()
  const [confirm, setConfirm] = useState(false)
  if (loading && !c) return <Loading />
  if (error) return <ErrorBox message={error} />
  const count = (s: string) => Number(c.counts.find((x: any) => x.status === s)?.n ?? 0)
  const refresh = () => { reload(); onChange() }
  return (
    <Card className="mb-5 flex flex-col gap-4 p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-3"><h2 className="text-lg font-bold">{c.company}</h2><Badge status={c.status} />{c.pause_reason && <span className="text-sm text-red-700">{c.pause_reason}</span>}</div>
        <button className="text-sm font-semibold text-brand-700" onClick={() => navigate('/admin/campaign')}>Tutup</button>
      </div>
      <div className="text-sm text-gray-700">{c.brief.product} · {c.business_types.join(', ')} · {c.cities.join(', ')} · deadline {tanggal(c.deadline)}</div>
      <div className="flex flex-wrap gap-4 text-sm">
        <span>Approved <strong>{count('approved')}</strong></span><span>Terkirim <strong>{count('delivered')}</strong></span>
        <span>Ditahan <strong>{count('needs_review')}</strong></span><span>Kuota <strong>{c.quota}</strong></span>
      </div>
      <Notice msg={act.msg} />
      <div className="flex flex-wrap gap-2">
        {['awaiting_delivery', 'running', 'paused'].includes(c.status) && count('approved') > 0 && <Button variant="primary" onClick={() => setConfirm(true)}>Kirim laporan ({count('approved')} approved)</Button>}
        {c.status === 'running' && <Button disabled={act.busy} onClick={() => act.run(async () => { await api(`/api/v1/admin/campaigns/${id}/pause`, { method: 'POST' }); refresh() })}>Jeda</Button>}
        {c.status === 'paused' && <Button disabled={act.busy} onClick={() => act.run(async () => { await api(`/api/v1/admin/campaigns/${id}/resume`, { method: 'POST' }); refresh() })}>Lanjutkan</Button>}
        <Link to={`/admin/prospek?campaign=${id}`} className="inline-flex min-h-10 items-center rounded-lg border border-gray-300 px-4 text-sm font-semibold">Lihat prospek</Link>
      </div>
      <div>
        <h3 className="mb-2 text-sm font-semibold">Job agent</h3>
        <Table head={['Jenis', 'Status', 'Target', 'Percobaan', 'Heartbeat', 'Catatan']} empty={c.jobs.length === 0}>
          {c.jobs.map((j: any) => (
            <tr key={j.id}><td>{j.kind}</td><td><Badge status={j.status} /></td><td>{j.target}</td><td>{j.attempts}</td><td className="whitespace-nowrap">{tanggal(j.heartbeat_at, true)}</td><td className="max-w-xs text-xs text-gray-700">{j.error || j.summary}</td></tr>
          ))}
        </Table>
      </div>
      <Confirm open={confirm} title="Kirim laporan ke klien?" confirmLabel="Kirim" busy={act.busy} onCancel={() => setConfirm(false)}
        onConfirm={() => act.run(async () => { await api(`/api/v1/admin/campaigns/${id}/deliver`, { method: 'POST', body: { force: c.status !== 'awaiting_delivery' } }); setConfirm(false); refresh() }, 'Laporan dikirim.')}>
        {c.status !== 'awaiting_delivery' ? `Kuota belum penuh. ${count('approved')} prospek dikirim sebagai pengiriman sebagian.` : 'Prospek Approved terbaik dikirim ke email klien sebagai CSV.'}
      </Confirm>
    </Card>
  )
}

export function Prospects() {
  const q = new URLSearchParams(location.search)
  const [status, setStatus] = useState(q.get('status') ?? '')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState<any>(null)
  const campaign = q.get('campaign') ?? ''
  const params = new URLSearchParams({ ...(campaign && { campaign }), ...(status && { status }), ...(search && { q: search }), page: String(page) })
  const { data, error, loading, reload } = useApi<any>(`/api/v1/admin/prospects?${params}`)
  const act = useAction()
  const [reason, setReason] = useState('')
  useEffect(() => setPage(1), [status, search])
  const decide = (s: 'approved' | 'rejected') => act.run(async () => { await api(`/api/v1/admin/prospects/${sel.id}/status`, { method: 'POST', body: { status: s, reason } }); setSel(null); setReason(''); reload() })
  return (
    <>
      <Title>Prospek &amp; QC</Title>
      <div className="flex flex-wrap items-start gap-4">
        <Card className="min-w-0 flex-[3_1_520px]">
          <div className="flex flex-wrap gap-2 border-b border-gray-200 p-3">
            <input type="search" aria-label="Cari prospek" placeholder="Cari nama, kota, domain" className={`${inputCls} max-w-xs`} value={search} onChange={(e) => setSearch(e.target.value)} />
            {[['', 'Semua'], ['needs_review', 'Ditahan'], ['approved', 'Approved'], ['delivered', 'Terkirim'], ['rejected', 'Ditolak']].map(([k, l]) => (
              <Button key={k} variant={status === k ? 'primary' : 'secondary'} onClick={() => setStatus(k)}>{l}</Button>
            ))}
          </div>
          {loading && <Loading />}
          {error && <div className="p-3"><ErrorBox message={error} onRetry={reload} /></div>}
          {data && (
            <>
              <Table head={['Nama usaha', 'Kategori', 'Kota', 'Skor', 'Klien', 'Status']} empty={data.items.length === 0}>
                {data.items.map((p: any) => (
                  <tr key={p.id} className={`cursor-pointer hover:bg-gray-50 ${sel?.id === p.id ? 'bg-brand-50' : ''}`} onClick={() => setSel(p)}>
                    <td><div className="font-semibold">{p.name}</div><div className="text-xs text-gray-600">{p.website}</div></td><td>{p.category}</td><td>{p.city}</td>
                    <td><strong>{p.score}</strong></td><td className="text-xs">{p.client}</td><td><Badge status={p.status} />{p.reported_at && <span className="ml-1"><Badge tone="red">dilaporkan</Badge></span>}</td>
                  </tr>
                ))}
              </Table>
              <div className="flex items-center justify-between p-3 text-sm text-gray-600">
                <span>{data.total} prospek · halaman {data.page}</span>
                <div className="flex gap-2"><Button disabled={page <= 1} onClick={() => setPage(page - 1)}>Sebelumnya</Button><Button disabled={page * data.page_size >= data.total} onClick={() => setPage(page + 1)}>Berikutnya</Button></div>
              </div>
            </>
          )}
        </Card>
        <Card className="flex min-w-0 flex-[2_1_320px] flex-col gap-3 p-5">
          {!sel ? <Empty title="Pilih prospek">Detail, skor per kriteria, dan sumber tampil di sini.</Empty> : (
            <>
              <div className="flex items-start justify-between gap-2"><h2 className="text-lg font-bold">{sel.name}</h2><Badge status={sel.status} /></div>
              <div className="text-sm text-gray-700">{sel.category} · {sel.city}{sel.province ? `, ${sel.province}` : ''}</div>
              <div className="text-sm">{[sel.website, sel.company_email, sel.company_phone].filter(Boolean).join(' · ') || 'Tanpa kontak'}</div>
              {sel.qc_reason && <div className="text-sm text-red-700">Alasan QC: {sel.qc_reason}</div>}
              {sel.report_note && <div className="text-sm text-red-700">Laporan klien: {sel.report_note}</div>}
              <div className="flex flex-col gap-2">
                <div className="flex justify-between text-sm font-semibold"><span>Skor kecocokan ICP</span><span>{sel.score} / 100</span></div>
                {(sel.criteria ?? []).map((c: any) => (
                  <div key={c.key}>
                    <div className="flex justify-between text-xs"><span>{c.label} ({c.max})</span><span className="font-semibold">{c.unknown ? 'unknown' : c.score}</span></div>
                    <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-gray-100"><div className={`h-full ${c.unknown ? 'bg-amber-500' : 'bg-brand-600'}`} style={{ width: `${c.unknown ? 100 : (c.score / c.max) * 100}%` }} /></div>
                    <div className="mt-0.5 text-xs text-gray-600">{c.evidence || 'Tidak ada bukti'}</div>
                  </div>
                ))}
              </div>
              <div>
                <div className="text-sm font-semibold">Sumber</div>
                <ul className="list-disc pl-5 text-xs">{(sel.sources ?? []).map((s: any) => <li key={s.url}><a href={s.url} target="_blank" rel="noreferrer noopener" className="text-brand-700 break-all">{s.url}</a> · {tanggal(s.verified_at)}</li>)}</ul>
              </div>
              {['needs_review', 'approved', 'rejected'].includes(sel.status) && (
                <>
                  <Field label="Catatan keputusan"><input className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
                  <Notice msg={act.msg} />
                  <div className="flex gap-2">
                    <Button variant="success" disabled={act.busy} onClick={() => decide('approved')} className="flex-1">Approve</Button>
                    <Button variant="danger" disabled={act.busy} onClick={() => decide('rejected')} className="flex-1">Tolak</Button>
                  </div>
                </>
              )}
            </>
          )}
        </Card>
      </div>
    </>
  )
}

export function Settings({ me }: { me: Me }) {
  const { data: s, error, loading, reload } = useApi<any>('/api/v1/admin/settings')
  const act = useAction()
  const [newToken, setNewToken] = useState('')
  const [tokenName, setTokenName] = useState('')
  const [sup, setSup] = useState({ business_name: '', city: '', website: '', reason: '' })
  const [level, setLevel] = useState('')
  const owner = me.role === 'owner'
  if (loading && !s) return <Loading />
  if (error) return <ErrorBox message={error} onRetry={reload} />
  const save = (body: any, ok: string) => act.run(async () => { await api('/api/v1/admin/settings', { method: 'PUT', body }); reload() }, ok)
  return (
    <>
      <Title>Pengaturan</Title>
      <Notice msg={act.msg} />
      <div className="mt-3 grid gap-4 lg:grid-cols-2">
        <Card className="flex flex-col gap-3 p-5">
          <h2 className="font-semibold">Tingkat otonomi</h2>
          <p className="text-sm text-gray-700">Kalibrasi: pengiriman menunggu persetujuanmu. Semi-otonom dan otonom: laporan dikirim otomatis. Naikkan tingkat hanya setelah kesalahan QC terbukti di bawah 5%.</p>
          <div className="flex flex-wrap gap-2">
            {['calibration', 'semi', 'autonomous'].map((l) => <Button key={l} disabled={!owner} variant={s.autonomy_level === l ? 'primary' : 'secondary'} onClick={() => setLevel(l)}><Badge status={l} /></Button>)}
          </div>
        </Card>
        <Card className="flex flex-col gap-2 p-5 text-sm">
          <h2 className="font-semibold">Integrasi</h2>
          <div>iPaymu: <strong>{s.ipaymu_ready ? s.ipaymu_mode : 'belum aktif'}</strong> · diatur lewat env server</div>
          <div className="break-all">URL callback: <code className="text-xs">{s.callback_url}</code></div>
          <div>Email: <strong>{s.email_ready ? 'aktif' : 'belum aktif'}</strong> · Telegram: <strong>{s.telegram_ready ? 'aktif' : 'belum aktif'}</strong></div>
          <div className="break-all">Endpoint MCP agent: <code className="text-xs">{s.mcp_url}</code></div>
        </Card>
        <Card className="lg:col-span-2">
          <h2 className="p-4 font-semibold">Paket dan harga</h2>
          <Table head={['Paket', 'Harga (Rp)', 'Kuota', 'Hari', 'Aktif', '']}>{s.packages.map((p: any) => <PackageRow key={p.id} p={p} owner={owner} onSaved={reload} />)}</Table>
        </Card>
        <Card className="flex flex-col gap-3 p-5">
          <h2 className="font-semibold">Token ARVE AGENT</h2>
          {newToken && <div className="rounded-lg bg-green-50 p-3 text-sm text-green-900">Salin sekarang, token tidak ditampilkan lagi:<code className="mt-1 block break-all font-mono text-xs">{newToken}</code></div>}
          <ul className="flex flex-col gap-2 text-sm">
            {s.agent_tokens.map((t: any) => (
              <li key={t.id} className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-gray-200 p-2">
                <span><strong>{t.name}</strong> · dipakai {tanggal(t.last_used_at, true)} {t.revoked_at && <Badge tone="gray">dicabut</Badge>}</span>
                {!t.revoked_at && owner && <Button variant="danger" disabled={act.busy} onClick={() => act.run(async () => { await api(`/api/v1/admin/agent-tokens/${t.id}/revoke`, { method: 'POST' }); reload() })}>Cabut</Button>}
              </li>
            ))}
          </ul>
          {owner && (
            <div className="flex gap-2">
              <input aria-label="Nama token" className={inputCls} placeholder="Nama, mis. agent-vps" value={tokenName} onChange={(e) => setTokenName(e.target.value)} />
              <Button disabled={act.busy || !tokenName} onClick={() => act.run(async () => { const r = await api<any>('/api/v1/admin/agent-tokens', { method: 'POST', body: { name: tokenName } }); setNewToken(r.token); setTokenName(''); reload() })}>Buat</Button>
            </div>
          )}
        </Card>
        <Card className="flex flex-col gap-3 p-5">
          <h2 className="font-semibold">Catat permintaan hapus data</h2>
          <p className="text-sm text-gray-700">Untuk permintaan yang masuk lewat email atau telepon. Halaman publik /hapus-data memproses otomatis.</p>
          <div className="grid gap-2 sm:grid-cols-2">
            <input aria-label="Nama usaha" className={inputCls} placeholder="Nama usaha" value={sup.business_name} onChange={(e) => setSup({ ...sup, business_name: e.target.value })} />
            <input aria-label="Kota" className={inputCls} placeholder="Kota" value={sup.city} onChange={(e) => setSup({ ...sup, city: e.target.value })} />
            <input aria-label="Website" className={inputCls} placeholder="Website" value={sup.website} onChange={(e) => setSup({ ...sup, website: e.target.value })} />
            <input aria-label="Alasan" className={inputCls} placeholder="Alasan" value={sup.reason} onChange={(e) => setSup({ ...sup, reason: e.target.value })} />
          </div>
          <Button disabled={act.busy || (!sup.business_name && !sup.website)} onClick={() => act.run(async () => { const r = await api<any>('/api/v1/admin/suppression', { method: 'POST', body: sup }); setSup({ business_name: '', city: '', website: '', reason: '' }); return r }, 'Masuk suppression list. Data terkait dihapus.')}>Hapus dan blokir</Button>
        </Card>
      </div>
      <Confirm open={!!level} title="Ubah tingkat otonomi?" confirmLabel="Ubah" busy={act.busy} onCancel={() => setLevel('')}
        onConfirm={() => save({ autonomy_level: level }, 'Tingkat otonomi diperbarui.').then(() => setLevel(''))}>
        {level === 'calibration' ? 'Laporan akan menunggu persetujuanmu sebelum dikirim.' : 'Laporan yang memenuhi kuota akan dikirim ke klien tanpa persetujuanmu.'}
      </Confirm>
    </>
  )
}

function PackageRow({ p, owner, onSaved }: { p: any; owner: boolean; onSaved: () => void }) {
  const [f, setF] = useState(p)
  const act = useAction()
  const dirty = JSON.stringify(f) !== JSON.stringify(p)
  return (
    <tr>
      <td><input aria-label="Nama paket" className={inputCls} disabled={!owner} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></td>
      <td><input aria-label="Harga" type="number" className={inputCls} disabled={!owner} value={f.price} onChange={(e) => setF({ ...f, price: Number(e.target.value) })} /></td>
      <td><input aria-label="Kuota" type="number" className={inputCls} disabled={!owner} value={f.quota} onChange={(e) => setF({ ...f, quota: Number(e.target.value) })} /></td>
      <td><input aria-label="Hari" type="number" className={inputCls} disabled={!owner} value={f.days} onChange={(e) => setF({ ...f, days: Number(e.target.value) })} /></td>
      <td><input aria-label="Aktif" type="checkbox" className="h-4 w-4" disabled={!owner} checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} /></td>
      <td>{owner && <Button disabled={!dirty || act.busy} onClick={() => act.run(async () => { await api(`/api/v1/admin/packages/${p.id}`, { method: 'PUT', body: f }); onSaved() })}>{act.msg && !act.msg.ok ? 'Gagal' : 'Simpan'}</Button>}</td>
    </tr>
  )
}

export function Audit() {
  const { data, error, loading, reload } = useApi<{ items: any[] }>('/api/v1/admin/audit')
  return (
    <>
      <Title>Audit log</Title>
      <Card>
        {loading && <Loading />}
        {error && <div className="p-3"><ErrorBox message={error} onRetry={reload} /></div>}
        {data && (
          <Table head={['Waktu', 'Pelaku', 'Aksi', 'Objek', 'Detail']} empty={data.items.length === 0}>
            {data.items.map((a) => (
              <tr key={a.id}><td className="whitespace-nowrap">{tanggal(a.created_at, true)}</td><td>{a.actor}</td><td className="font-mono text-xs">{a.action}</td><td className="font-mono text-xs">{a.object}</td><td className="max-w-sm truncate text-xs text-gray-600">{JSON.stringify(a.detail)}</td></tr>
            ))}
          </Table>
        )}
      </Card>
    </>
  )
}
