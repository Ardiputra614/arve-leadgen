// Halaman publik: landing, form pesanan, portal order, opt-out, privasi, syarat layanan.
import { useEffect, useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { api, Badge, Button, Card, Confirm, Empty, ErrorBox, Field, inputCls, Link, Loading, navigate, Notice, rupiah, tanggal, useAction, useApi } from './lib'

type Pkg = { id: string; code: string; name: string; price: number; quota: number; days: number }

function Shell({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-screen flex-col">
      <header className="border-b border-gray-200 bg-white">
        <div className="mx-auto flex max-w-5xl items-center justify-between gap-4 px-4 py-3">
          <Link to="/" className="flex items-center gap-2 font-bold text-gray-900">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-brand-600 text-sm text-white">AL</span>ARVE Leadgen
          </Link>
          <Link to="/#paket" className="text-sm font-semibold text-brand-700">Lihat paket</Link>
        </div>
      </header>
      <main className="mx-auto w-full max-w-5xl flex-1 px-4 py-8">{children}</main>
      <footer className="border-t border-gray-200 bg-white">
        <div className="mx-auto flex max-w-5xl flex-wrap gap-x-6 gap-y-2 px-4 py-5 text-sm text-gray-600">
          <span>© ARVE Leadgen</span>
          <Link to="/privasi" className="text-gray-700 hover:text-gray-900">Kebijakan privasi</Link>
          <Link to="/syarat" className="text-gray-700 hover:text-gray-900">Syarat layanan</Link>
          <Link to="/hapus-data" className="text-gray-700 hover:text-gray-900">Hapus data usaha saya</Link>
        </div>
      </footer>
    </div>
  )
}

export function Home() {
  const { data, error, loading, reload } = useApi<{ packages: Pkg[] }>('/api/v1/public/packages')
  useEffect(() => { if (location.hash === '#paket') document.getElementById('paket')?.scrollIntoView() }, [data])
  return (
    <Shell>
      <section className="flex flex-col gap-4 py-6">
        <h1 className="max-w-3xl text-3xl font-bold leading-tight sm:text-4xl">Daftar calon pelanggan B2B yang relevan, bersumber, dan sudah diperiksa.</h1>
        <p className="max-w-2xl text-lg text-gray-700">Ceritakan produk Anda dan siapa target pembelinya. Kami meriset bisnis yang cocok dari sumber publik, memeriksa kualitasnya, lalu mengirim laporan siap pakai.</p>
        <div className="flex flex-wrap gap-3"><Link to="#paket" className="inline-flex min-h-11 items-center rounded-lg bg-brand-600 px-5 font-semibold text-white hover:bg-brand-700">Pilih paket</Link></div>
      </section>
      <section className="grid gap-4 py-6 sm:grid-cols-3">
        {[
          ['1. Isi brief', 'Produk Anda, jenis bisnis target, dan kota. Selesai dalam 3 menit.'],
          ['2. Riset dan pemeriksaan', 'Setiap prospek punya sumber publik dan skor kecocokan dengan target Anda.'],
          ['3. Terima laporan', 'File CSV dikirim ke email dan bisa diunduh dari halaman order Anda.'],
        ].map(([t, d]) => (
          <Card key={t} className="p-5"><div className="font-semibold">{t}</div><p className="mt-1 text-sm text-gray-700">{d}</p></Card>
        ))}
      </section>
      <section id="paket" className="flex flex-col gap-4 py-6">
        <h2 className="text-2xl font-bold">Paket</h2>
        {loading && <Loading />}
        {error && <ErrorBox message={error} onRetry={reload} />}
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {data?.packages.map((p) => (
            <Card key={p.id} className="flex flex-col gap-3 p-5">
              <div className="font-semibold">{p.name}</div>
              <div className="text-2xl font-bold">{rupiah(p.price)}</div>
              <div className="text-sm text-gray-700">{p.quota} prospek lolos pemeriksaan kualitas</div>
              <Link to={`/pesan/${p.code}`} className="mt-auto inline-flex min-h-10 items-center justify-center rounded-lg bg-brand-600 px-4 text-sm font-semibold text-white hover:bg-brand-700">Pesan {p.name}</Link>
            </Card>
          ))}
        </div>
        <p className="text-sm text-gray-600">Yang kami kirim adalah data perusahaan (nama usaha, kategori, lokasi, website, kontak resmi usaha, sumber). Kami tidak menjual kontak pribadi dan tidak menjamin prospek membeli. Skor mengukur kecocokan dengan target Anda.</p>
      </section>
    </Shell>
  )
}

const splitList = (s: string) => s.split(/[,\n]/).map((x) => x.trim()).filter(Boolean)

export function OrderForm({ code }: { code: string }) {
  const { data, error, loading, reload } = useApi<{ packages: Pkg[] }>('/api/v1/public/packages')
  const pkg = useMemo(() => data?.packages.find((p) => p.code === code), [data, code])
  const [f, setF] = useState({ company: '', contact_name: '', email: '', phone: '', website: '', product: '', business_types: '', cities: '', icp: '', exclusions: '', accept: false })
  const { busy, msg, run } = useAction()
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })

  async function submit(e: FormEvent) {
    e.preventDefault()
    await run(async () => {
      const res = await api<{ reference: string; token: string; checkout_url?: string; status: string }>('/api/v1/public/orders', {
        method: 'POST',
        body: { package_code: code, company: f.company, contact_name: f.contact_name, email: f.email, phone: f.phone, website: f.website, accept_terms: f.accept,
          brief: { product: f.product, business_types: splitList(f.business_types), cities: splitList(f.cities), icp: f.icp, exclusions: f.exclusions } },
      })
      try { localStorage.setItem(`lg:${res.reference}`, res.token) } catch { /* penyimpanan tidak tersedia */ }
      if (res.checkout_url) window.location.href = res.checkout_url
      else navigate(`/o/${res.reference}?t=${encodeURIComponent(res.token)}`)
    })
  }

  return (
    <Shell>
      {loading && <Loading />}
      {error && <ErrorBox message={error} onRetry={reload} />}
      {data && !pkg && <Empty title="Paket tidak tersedia"><Link to="/#paket" className="text-brand-700">Lihat paket lain</Link></Empty>}
      {pkg && (
        <form onSubmit={submit} className="mx-auto flex max-w-2xl flex-col gap-5">
          <div>
            <h1 className="text-2xl font-bold">Pesan paket {pkg.name}</h1>
            <p className="mt-1 text-gray-700">{rupiah(pkg.price)} · {pkg.quota} prospek lolos pemeriksaan kualitas</p>
          </div>
          <Card className="flex flex-col gap-4 p-5">
            <h2 className="font-semibold">Data perusahaan Anda</h2>
            <Field label="Nama perusahaan"><input required className={inputCls} value={f.company} onChange={set('company')} /></Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Nama kontak"><input required className={inputCls} value={f.contact_name} onChange={set('contact_name')} /></Field>
              <Field label="Email bisnis" hint="Laporan dan link order dikirim ke sini."><input required type="email" className={inputCls} value={f.email} onChange={set('email')} /></Field>
              <Field label="Telepon bisnis (opsional)"><input className={inputCls} value={f.phone} onChange={set('phone')} /></Field>
              <Field label="Website (opsional)"><input className={inputCls} value={f.website} onChange={set('website')} placeholder="https://" /></Field>
            </div>
          </Card>
          <Card className="flex flex-col gap-4 p-5">
            <h2 className="font-semibold">Brief target</h2>
            <Field label="Produk atau jasa Anda"><textarea required rows={2} className={inputCls} value={f.product} onChange={set('product')} placeholder="Contoh: kemasan makanan, box kue, paper bag" /></Field>
            <Field label="Jenis bisnis target" hint="Pisahkan dengan koma. Maksimal 6."><input required className={inputCls} value={f.business_types} onChange={set('business_types')} placeholder="Bakery, katering, restoran" /></Field>
            <Field label="Kota target" hint="Pisahkan dengan koma. Maksimal 5."><input required className={inputCls} value={f.cities} onChange={set('cities')} placeholder="Bandung, Cimahi" /></Field>
            <Field label="Profil pelanggan ideal (opsional)"><textarea rows={2} className={inputCls} value={f.icp} onChange={set('icp')} placeholder="Contoh: menjual produk dibawa pulang, aktif berjualan bulan ini" /></Field>
            <Field label="Yang dikecualikan (opsional)"><textarea rows={2} className={inputCls} value={f.exclusions} onChange={set('exclusions')} placeholder="Contoh: waralaba nasional, pelanggan kami yang sudah ada" /></Field>
            <p className="text-xs text-gray-600">Kami hanya mengumpulkan data perusahaan. Permintaan nomor HP atau data pribadi akan ditolak.</p>
          </Card>
          <label className="flex items-start gap-3 text-sm">
            <input type="checkbox" className="mt-1 h-4 w-4" checked={f.accept} onChange={(e) => setF({ ...f, accept: e.target.checked })} />
            <span>Saya setuju dengan <Link to="/syarat" className="text-brand-700 underline">syarat layanan</Link>: data hanya untuk penawaran B2B yang sah, tidak untuk spam atau dijual ulang.</span>
          </label>
          <Notice msg={msg} />
          <Button type="submit" variant="primary" disabled={busy || !f.accept} className="min-h-11">{busy ? 'Memproses…' : `Lanjut ke pembayaran ${rupiah(pkg.price)}`}</Button>
        </form>
      )}
    </Shell>
  )
}

type PortalOrder = {
  reference: string; status: string; package_name: string; price: number; quota: number; company: string; contact_name: string; email: string
  brief: { product: string; business_types: string[]; cities: string[] }; expires_at: string; paid_at: string | null; checkout_url?: string
  campaign?: { status: string; approved: number; delivered: number; deadline: string; delivered_at: string | null }
}
type PortalProspect = { id: string; name: string; category: string; city: string; website: string; email: string; phone: string; score: number; fit: string; evidence: string; sources: string[]; reported: boolean }

export function Portal({ reference }: { reference: string }) {
  const params = new URLSearchParams(location.search)
  const token = params.get('t') ?? (() => { try { return localStorage.getItem(`lg:${reference}`) ?? '' } catch { return '' } })()
  const back = params.get('bayar')
  const path = `/api/v1/portal/orders/${encodeURIComponent(reference)}?t=${encodeURIComponent(token)}${back === 'selesai' ? '&check=1' : ''}`
  const { data: o, error, loading, reload } = useApi<PortalOrder>(token ? path : null)
  const delivered = (o?.campaign?.delivered ?? 0) > 0
  const prospects = useApi<{ prospects: PortalProspect[] }>(delivered ? `/api/v1/portal/orders/${encodeURIComponent(reference)}/prospects?t=${encodeURIComponent(token)}` : null)
  const pay = useAction()
  const [report, setReport] = useState<PortalProspect | null>(null)
  const [note, setNote] = useState('')
  const rep = useAction()

  useEffect(() => { if (token && params.get('t')) { try { localStorage.setItem(`lg:${reference}`, token) } catch { /* */ } } }, [token])
  useEffect(() => {
    if (o?.status !== 'awaiting_payment' || back !== 'selesai') return
    const t = setTimeout(reload, 8000)
    return () => clearTimeout(t)
  }, [o, back, reload])

  if (!token) return <Shell><Empty title="Link order tidak lengkap">Buka link dari email konfirmasi pesanan Anda.</Empty></Shell>
  return (
    <Shell>
      {loading && !o && <Loading />}
      {error && <ErrorBox message={error === 'Tidak ditemukan.' ? 'Order tidak ditemukan. Periksa kembali link dari email Anda.' : error} onRetry={reload} />}
      {o && (
        <div className="flex flex-col gap-5">
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="text-2xl font-bold">Order {o.reference}</h1>
            <Badge status={o.campaign ? o.campaign.status : o.status} />
          </div>
          <p className="text-sm text-gray-700">{o.company} · paket {o.package_name} · {rupiah(o.price)} · simpan halaman ini, link-nya bersifat rahasia.</p>
          {o.status === 'awaiting_payment' && (
            <Card className="flex flex-col gap-3 p-5">
              <div className="font-semibold">{back === 'selesai' ? 'Menunggu konfirmasi pembayaran dari iPaymu…' : 'Menunggu pembayaran'}</div>
              <p className="text-sm text-gray-700">Batas bayar {tanggal(o.expires_at, true)}. Status berubah otomatis setelah pembayaran terkonfirmasi.</p>
              <Notice msg={pay.msg} />
              <div className="flex flex-wrap gap-2">
                <Button variant="primary" disabled={pay.busy} onClick={() => pay.run(async () => {
                  const r = await api<{ checkout_url: string }>(`/api/v1/portal/orders/${encodeURIComponent(o.reference)}/pay`, { method: 'POST', headers: { 'X-Order-Token': token } })
                  window.location.href = r.checkout_url
                })}>Bayar sekarang</Button>
                <Button onClick={reload}>Cek status</Button>
              </div>
            </Card>
          )}
          {o.status === 'needs_review' && <Card className="p-5 text-sm text-gray-700">Brief Anda sedang kami tinjau sebelum pembayaran. Kami akan menghubungi email {o.email}.</Card>}
          {(o.status === 'expired' || o.status === 'cancelled') && <Card className="p-5 text-sm text-gray-700">Order ini sudah tidak aktif. <Link to="/#paket" className="text-brand-700">Buat pesanan baru</Link>.</Card>}
          {o.status === 'review_required' && <Card className="p-5 text-sm text-gray-700">Pembayaran Anda sedang kami cek secara manual. Tidak perlu membayar ulang.</Card>}
          {o.campaign && (
            <Card className="flex flex-col gap-3 p-5">
              <div className="font-semibold">Progres riset</div>
              <div className="flex justify-between text-sm"><span>Prospek lolos pemeriksaan</span><strong>{Math.min(o.campaign.approved + o.campaign.delivered, o.quota)} / {o.quota}</strong></div>
              <div className="h-2.5 overflow-hidden rounded-full bg-gray-100"><div className="h-full bg-brand-600" style={{ width: `${Math.min(100, ((o.campaign.approved + o.campaign.delivered) / o.quota) * 100)}%` }} /></div>
              <p className="text-sm text-gray-700">Perkiraan selesai paling lambat {tanggal(o.campaign.deadline)}. Laporan dikirim ke {o.email}.</p>
            </Card>
          )}
          {delivered && (
            <Card>
              <div className="flex flex-wrap items-center justify-between gap-3 p-4">
                <div className="font-semibold">Laporan prospek</div>
                <a className="inline-flex min-h-10 items-center rounded-lg bg-brand-600 px-4 text-sm font-semibold text-white" href={`/api/v1/portal/orders/${encodeURIComponent(o.reference)}/report.csv?t=${encodeURIComponent(token)}`}>Unduh CSV</a>
              </div>
              {prospects.loading && <Loading />}
              {prospects.error && <ErrorBox message={prospects.error} onRetry={prospects.reload} />}
              <ul className="divide-y divide-gray-100">
                {prospects.data?.prospects.map((p) => (
                  <li key={p.id} className="flex flex-col gap-1 p-4 sm:flex-row sm:items-start sm:justify-between">
                    <div className="min-w-0">
                      <div className="font-semibold">{p.name} <span className="text-sm font-normal text-gray-600">· {p.category} · {p.city}</span></div>
                      <div className="text-sm text-gray-700">{p.evidence}</div>
                      <div className="text-xs text-gray-600">{[p.website, p.email, p.phone].filter(Boolean).join(' · ')}</div>
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      <span className="text-sm"><strong>{p.score}</strong> {p.fit}</span>
                      {p.reported ? <Badge tone="gray">Dilaporkan</Badge> : <Button onClick={() => { setReport(p); setNote(''); rep.setMsg(null) }}>Laporkan salah</Button>}
                    </div>
                  </li>
                ))}
              </ul>
              <p className="p-4 text-xs text-gray-600">Data yang salah (tutup, salah kategori, tidak bisa diverifikasi) bisa dilaporkan dalam 14 hari untuk diganti.</p>
            </Card>
          )}
          <Confirm open={!!report} title={`Laporkan ${report?.name ?? ''}`} confirmLabel="Kirim laporan" busy={rep.busy}
            onCancel={() => setReport(null)}
            onConfirm={() => rep.run(async () => {
              await api(`/api/v1/portal/orders/${encodeURIComponent(reference)}/prospects/${report!.id}/report`, { method: 'POST', headers: { 'X-Order-Token': token }, body: { note } })
              setReport(null)
              prospects.reload()
            })}>
            <div className="flex flex-col gap-2">
              <span>Jelaskan masalahnya. Pengganti dicarikan otomatis.</span>
              <textarea rows={3} className={inputCls} value={note} onChange={(e) => setNote(e.target.value)} placeholder="Contoh: usaha sudah tutup sejak Oktober" />
              <Notice msg={rep.msg} />
            </div>
          </Confirm>
        </div>
      )}
    </Shell>
  )
}

export function OptOut() {
  const [f, setF] = useState({ business_name: '', city: '', website: '', reason: '' })
  const { busy, msg, run } = useAction()
  return (
    <Shell>
      <form className="mx-auto flex max-w-xl flex-col gap-4" onSubmit={(e) => { e.preventDefault(); void run(() => api('/api/v1/public/optout', { method: 'POST', body: f }), 'Permintaan diproses. Data usaha ini dihapus dan tidak akan dikumpulkan lagi.') }}>
        <h1 className="text-2xl font-bold">Hapus data usaha Anda</h1>
        <p className="text-gray-700">Pemilik usaha bisa meminta datanya dihapus dari ARVE Leadgen. Permintaan diproses otomatis, dan usaha Anda tidak akan diriset lagi.</p>
        <Field label="Nama usaha"><input className={inputCls} value={f.business_name} onChange={(e) => setF({ ...f, business_name: e.target.value })} /></Field>
        <Field label="Kota"><input className={inputCls} value={f.city} onChange={(e) => setF({ ...f, city: e.target.value })} /></Field>
        <Field label="Website (bila ada)"><input className={inputCls} value={f.website} onChange={(e) => setF({ ...f, website: e.target.value })} /></Field>
        <Field label="Alasan (opsional)"><input className={inputCls} value={f.reason} onChange={(e) => setF({ ...f, reason: e.target.value })} /></Field>
        <Notice msg={msg} />
        <Button type="submit" variant="primary" disabled={busy || (!f.business_name && !f.website)}>{busy ? 'Memproses…' : 'Hapus data'}</Button>
      </form>
    </Shell>
  )
}

export function Privacy() {
  return (
    <Shell>
      <article className="mx-auto flex max-w-3xl flex-col gap-4 leading-relaxed text-gray-800">
        <h1 className="text-2xl font-bold text-gray-900">Kebijakan privasi</h1>
        <p className="rounded-lg bg-amber-50 p-3 text-sm text-amber-900">Draf. Wajib ditinjau konsultan hukum sebelum layanan berbayar dibuka.</p>
        <h2 className="text-lg font-semibold text-gray-900">Data yang kami kumpulkan tentang bisnis prospek</h2>
        <p>Hanya data perusahaan dari sumber publik: nama usaha, kategori, alamat usaha, website, email umum dan telepon kantor yang dipajang usaha, serta tautan sumbernya. Kami tidak mengumpulkan nama pemilik, nomor HP pribadi, atau email pribadi.</p>
        <h2 className="text-lg font-semibold text-gray-900">Data pelanggan kami</h2>
        <p>Nama perusahaan, nama kontak, email, telepon, dan brief yang Anda isi, untuk menjalankan pesanan dan mengirim laporan. Pembayaran diproses oleh iPaymu; kami tidak menyimpan data kartu atau rekening.</p>
        <h2 className="text-lg font-semibold text-gray-900">Penyimpanan dan penghapusan</h2>
        <p>Data prospek disimpan paling lama 12 bulan setelah laporan terakhir dikirim. Pemilik usaha bisa meminta datanya dihapus kapan saja lewat halaman <Link to="/hapus-data" className="text-brand-700 underline">hapus data</Link>.</p>
      </article>
    </Shell>
  )
}

export function Terms() {
  return (
    <Shell>
      <article className="mx-auto flex max-w-3xl flex-col gap-4 leading-relaxed text-gray-800">
        <h1 className="text-2xl font-bold text-gray-900">Syarat layanan</h1>
        <p className="rounded-lg bg-amber-50 p-3 text-sm text-amber-900">Draf. Wajib ditinjau konsultan hukum sebelum layanan berbayar dibuka.</p>
        <ul className="list-disc space-y-2 pl-5">
          <li>Pembayaran di muka. Riset dimulai setelah pembayaran terkonfirmasi.</li>
          <li>Kuota dihitung dari prospek yang lolos pemeriksaan kualitas.</li>
          <li>Bila kuota belum terpenuhi saat tenggat, kami memperpanjang hingga 7 hari. Bila masih kurang, Anda memilih refund sebagian atau kredit.</li>
          <li>Prospek yang tutup, salah kategori, atau tidak bisa diverifikasi dan dilaporkan dalam 14 hari diganti 1:1.</li>
          <li>Skor adalah kecocokan dengan target, bukan jaminan prospek merespons atau membeli.</li>
          <li>Data hanya untuk penawaran B2B yang sah. Dilarang spam, blast, atau menjual ulang data. Hormati permintaan berhenti dari prospek. Pelanggaran menghentikan layanan.</li>
        </ul>
      </article>
    </Shell>
  )
}
