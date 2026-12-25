import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import fs from 'fs'
import ts from 'typescript'
import path from 'path'

// Build of the local console (console/), the web UI that `wolveflow serve`
// embeds and the open-source edition publishes. vite.config.ts builds the
// hosted app.

const WEB_DIR = __dirname
const ALLOWLIST = path.resolve(WEB_DIR, '../oss/web_allowlist.txt')
const NPM_PACKAGES = path.resolve(WEB_DIR, '../oss/web_npm_packages.txt')

// Code the console must never bundle, with the reason. Matched against npm
// package names (npm:<name>) and against first-party paths relative to web/.
const FORBIDDEN: Array<[RegExp, string]> = [
  [/^npm:@clerk\//, 'Clerk sign-in is hosted-only'],
  [/^src\/components\/auth\//, 'hosted sign-in and token wiring'],
  [/^src\/utils\/(clerk|analytics|hostedRuntimeConfig)\.ts$/, 'hosted sign-in and analytics'],
  [/^src\/(main|App|routes)\.tsx$/, 'the hosted app entry point'],
  [/^src\/pages\/(index\.ts|SignIn|SignUp|Landing|landing-|Pricing|pricing-|Kafka|OpenSource|Guide|Blog|DocsPublic)/, 'marketing and sign-in pages'],
  [/^src\/(blog|components\/marketing)\//, 'marketing site'],
]

// A bundled module, as a first-party path relative to web/ or as the npm
// package it comes from: its name, and its directory relative to web/ (which
// differs from node_modules/<name> when npm nests a second version).
type ModuleKey = { file: string } | { npm: string; dir: string }

const moduleKey = (id: string): ModuleKey | null => {
  const clean = id.split('?')[0]
  if (clean.startsWith('\0')) return null
  const rel = path.relative(WEB_DIR, clean).split(path.sep).join('/')
  if (rel.startsWith('..') || path.isAbsolute(rel)) return null
  const nm = rel.lastIndexOf('node_modules/')
  if (nm < 0) return { file: rel }
  const parts = rel.slice(nm + 'node_modules/'.length).split('/')
  const name = parts[0].startsWith('@') ? `${parts[0]}/${parts[1]}` : parts[0]
  return { npm: name, dir: rel.slice(0, nm) + 'node_modules/' + name }
}

// First-party files in the TypeScript import graph of the console entry. It
// adds the files imported only for their types, which the bundle drops.
const typeGraphFiles = (): string[] => {
  const parsed = ts.getParsedCommandLineOfConfigFile(path.resolve(WEB_DIR, 'tsconfig.app.json'), {}, {
    ...ts.sys,
    onUnRecoverableConfigFileDiagnostic: (d) => {
      throw new Error(ts.flattenDiagnosticMessageText(d.messageText, '\n'))
    },
  })
  if (!parsed) throw new Error('cannot read tsconfig.app.json')
  const program = ts.createProgram([path.resolve(WEB_DIR, 'console/main.tsx')], parsed.options)
  return program
    .getSourceFiles()
    .map((f) => path.relative(WEB_DIR, f.fileName).split(path.sep).join('/'))
    .filter((rel) => !rel.startsWith('..') && !rel.includes('node_modules/'))
}

// Rewrites a checked-in list (UPDATE_WEB_ALLOWLIST=1) or reports how the
// build differs from it.
const checkList = (file: string, header: string, entries: string[]): string | null => {
  const want = header + entries.join('\n') + '\n'
  if (process.env.UPDATE_WEB_ALLOWLIST === '1') {
    fs.writeFileSync(file, want)
    return null
  }
  const have = fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : ''
  if (have === want) return null
  const listed = new Set(have.split('\n').filter((l) => l && !l.startsWith('#')))
  const added = entries.filter((e) => !listed.has(e)).map((e) => `  + ${e}`)
  const removed = [...listed].filter((e) => !entries.includes(e)).map((e) => `  - ${e}`)
  return `oss/${path.basename(file)} does not match the console bundle:\n${[...added, ...removed].join('\n')}`
}

// Fails the build if the console bundles forbidden code, or if its
// first-party files differ from oss/web_allowlist.txt. Run with
// UPDATE_WEB_ALLOWLIST=1 to rewrite the list after a reviewed change.
const consoleBoundary = (): Plugin => ({
  name: 'console-boundary',
  apply: 'build',
  generateBundle() {
    const files = new Set<string>()
    const npmDirs = new Set<string>()
    const keys = new Set<string>()
    for (const id of this.getModuleIds()) {
      const key = moduleKey(id)
      if (!key) continue
      if ('file' in key) {
        files.add(`web/${key.file}`)
        keys.add(key.file)
      } else {
        npmDirs.add(key.dir)
        keys.add(`npm:${key.npm}`)
      }
    }
    for (const rel of typeGraphFiles()) {
      files.add(`web/${rel}`)
      keys.add(rel)
    }
    const violations: string[] = []
    for (const key of keys) {
      for (const [pattern, reason] of FORBIDDEN) {
        if (pattern.test(key)) violations.push(`  ${key}: ${reason}`)
      }
    }
    if (violations.length > 0) {
      this.error(`the console bundles hosted-only code:\n${violations.sort().join('\n')}`)
    }

    const errors = [
      checkList(
        ALLOWLIST,
        '# First-party web files of the local console (web/console): its bundle and\n' +
          '# the files its TypeScript imports reach, including type-only imports.\n' +
          '# Checked by vite.console.config.ts on every `npm run build`.\n' +
          '# Regenerate after a reviewed change: (cd web && UPDATE_WEB_ALLOWLIST=1 npm run build:console)\n',
        [...files].sort(),
      ),
      checkList(
        NPM_PACKAGES,
        '# npm package directories (relative to web/) bundled into the local console.\n' +
          '# oss/notices.py reads it to write oss/licenses/npm.txt. Checked like oss/web_allowlist.txt.\n',
        [...npmDirs].sort(),
      ),
    ].filter((e): e is string => e !== null)
    if (errors.length > 0) {
      this.error(
        errors.join('\n') +
          '\nReview the change, then run: (cd web && UPDATE_WEB_ALLOWLIST=1 npm run build:console && python3 ../oss/notices.py npm)',
      )
    }
  },
})

export default defineConfig({
  root: path.resolve(WEB_DIR, 'console'),
  plugins: [react(), consoleBoundary()],
  server: {
    port: 5174,
    fs: { allow: [WEB_DIR] },
    proxy: {
      '/v1': { target: 'http://localhost:8080', changeOrigin: true },
      '/runtime-config.js': { target: 'http://localhost:8080', changeOrigin: true },
    },
  },
  build: {
    outDir: path.resolve(WEB_DIR, 'console/dist'),
    emptyOutDir: true,
    sourcemap: true,
  },
})
