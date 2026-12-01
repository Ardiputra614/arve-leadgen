// Build frontend: esbuild (bundle TSX) + Tailwind CSS v4 (compile API).
// Pemakaian: node scripts/build.mjs [--watch]
import * as esbuild from 'esbuild'
import { compile } from 'tailwindcss'
import { createHash } from 'node:crypto'
import fs from 'node:fs/promises'
import path from 'node:path'
import { createRequire } from 'node:module'

const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..')
const src = path.join(root, 'src')
const dist = path.join(root, 'dist')
const require = createRequire(import.meta.url)
const twDir = path.dirname(require.resolve('tailwindcss/package.json'))
const watch = process.argv.includes('--watch')

async function files(dir) {
  const out = []
  for (const e of await fs.readdir(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name)
    if (e.isDirectory()) out.push(...(await files(p)))
    else if (/\.(tsx?|html)$/.test(e.name)) out.push(p)
  }
  return out
}

async function buildCSS() {
  const input = await fs.readFile(path.join(src, 'styles.css'), 'utf8')
  const compiler = await compile(input, {
    base: src,
    loadStylesheet: async (id, base) => {
      const file = id === 'tailwindcss' ? path.join(twDir, 'index.css') : path.resolve(base, id)
      return { path: file, base: path.dirname(file), content: await fs.readFile(file, 'utf8') }
    },
  })
  const candidates = new Set()
  for (const f of await files(src)) {
    for (const t of (await fs.readFile(f, 'utf8')).split(/[^a-zA-Z0-9_\-:/.[\]#%()!@]+/)) if (t) candidates.add(t)
  }
  return compiler.build([...candidates])
}

const hash = (s) => createHash('sha256').update(s).digest('hex').slice(0, 10)

async function build() {
  const started = Date.now()
  await fs.rm(dist, { recursive: true, force: true })
  await fs.mkdir(path.join(dist, 'assets'), { recursive: true })
  const js = await esbuild.build({
    entryPoints: [path.join(src, 'main.tsx')], outfile: path.join(dist, 'assets', 'app.js'), bundle: true, minify: !watch, sourcemap: watch ? 'inline' : false, write: false,
    format: 'esm', target: ['es2020'], jsx: 'automatic', loader: { '.tsx': 'tsx', '.ts': 'ts' },
    define: { 'process.env.NODE_ENV': JSON.stringify(watch ? 'development' : 'production') }, logLevel: 'warning',
  })
  const code = js.outputFiles.find((f) => f.path.endsWith('.js')).text
  const css = await buildCSS()
  const jsName = `app-${hash(code)}.js`
  const cssName = `app-${hash(css)}.css`
  await fs.writeFile(path.join(dist, 'assets', jsName), code)
  await fs.writeFile(path.join(dist, 'assets', cssName), css)
  const html = (await fs.readFile(path.join(src, 'index.html'), 'utf8'))
    .replace('%CSS%', `/assets/${cssName}`).replace('%JS%', `/assets/${jsName}`)
  await fs.writeFile(path.join(dist, 'index.html'), html)
  await fs.cp(path.join(root, 'public'), dist, { recursive: true }).catch(() => {})
  console.log(`build selesai dalam ${Date.now() - started} ms → ${jsName} (${(code.length / 1024).toFixed(0)} KB), ${cssName} (${(css.length / 1024).toFixed(0)} KB)`)
}

await build()
if (watch) {
  console.log('memantau perubahan di src/ ...')
  let timer
  for await (const _ of fs.watch(src, { recursive: true })) {
    clearTimeout(timer)
    timer = setTimeout(() => build().catch((e) => console.error(e.message)), 150)
  }
}
