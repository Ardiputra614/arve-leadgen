import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { Audit, AdminLayout, Campaigns, Login, Orders, Overview, Prospects, Settings } from './admin'
import { Empty, Link, useLocation } from './lib'
import { Home, OptOut, OrderForm, Portal, Privacy, Terms } from './public'

function App() {
  const { path } = useLocation()
  let m: RegExpMatchArray | null
  if (path === '/') return <Home />
  if ((m = path.match(/^\/pesan\/([a-z0-9-]+)$/))) return <OrderForm code={m[1]} />
  if ((m = path.match(/^\/o\/(LG-[A-Z0-9]+)$/))) return <Portal key={m[1]} reference={m[1]} />
  if (path === '/hapus-data') return <OptOut />
  if (path === '/privasi') return <Privacy />
  if (path === '/syarat') return <Terms />
  if (path === '/admin/masuk') return <Login />
  if (path.startsWith('/admin')) {
    return (
      <AdminLayout path={path}>
        {(me) => {
          if (path === '/admin') return <Overview />
          if ((m = path.match(/^\/admin\/order(?:\/(LG-[A-Z0-9]+))?$/))) return <Orders key={m[1] ?? ''} reference={m[1]} />
          if ((m = path.match(/^\/admin\/campaign(?:\/([0-9a-f-]{36}))?$/))) return <Campaigns key={m[1] ?? ''} id={m[1]} />
          if (path === '/admin/prospek') return <Prospects key={location.search} />
          if (path === '/admin/pengaturan') return <Settings me={me} />
          if (path === '/admin/audit') return <Audit />
          return <Empty title="Halaman tidak ditemukan" />
        }}
      </AdminLayout>
    )
  }
  return (
    <div className="p-8"><Empty title="Halaman tidak ditemukan"><Link to="/" className="text-brand-700">Kembali ke beranda</Link></Empty></div>
  )
}

createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>)
