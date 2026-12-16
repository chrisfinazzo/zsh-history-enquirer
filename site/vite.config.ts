import type { HtmlTagDescriptor, Plugin, ResolvedConfig } from 'vite'
import type { DiskManifest } from './src/runtime/disk'
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { createRequire } from 'node:module'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'
import { patchXtermReflowSource } from './src/terminal/xterm-reflow-patch.ts'

const require = createRequire(import.meta.url)
const { version: unkernelVersion } = require('unkernel/package.json') as { version: string }
const kernelWasmBytes = statSync(require.resolve('unkernel/unkernel.wasm')).size

const COI_HEADERS = {
  'Cross-Origin-Opener-Policy': 'same-origin',
  'Cross-Origin-Embedder-Policy': 'require-corp',
} as const

const PRELOAD_FONTS = [
  { file: 'fonts/plus-jakarta-sans-latin-wght-normal.woff2', type: 'font/woff2' },
  { file: 'fonts/HackNerdFontMono-Regular.ttf', type: 'font/ttf' },
  { file: 'fonts/HackNerdFontMono-Bold.ttf', type: 'font/ttf' },
] as const

// Repository-root installer published verbatim; the documented entry point is the GitHub raw
// URL, and these routes keep `curl -fsSL https://zshireki.zthxxx.me/install | sh` from the
// 2.0.0 documentation serving the current script.
const INSTALL_SCRIPT_SOURCE = fileURLToPath(new URL('../install.sh', import.meta.url))
const INSTALL_SCRIPT_ROUTES = ['install', 'install.sh'] as const

/**
 * Inlines src/runtime/isolate-page.js at the top of production index.html so GitHub Pages
 * registers public/coi-sw.js early. Local dev/preview servers send COOP/COEP headers directly.
 */
function isolatePage(): Plugin {
  let base = '/'
  return {
    name: 'zshireki:isolate-page',
    apply: 'build',
    configResolved(resolved) {
      base = resolved.base
    },
    transformIndexHtml: {
      order: 'pre',
      handler() {
        const code = readFileSync(new URL('./src/runtime/isolate-page.js', import.meta.url), 'utf8')
          .replace(/^\s*\/\/.*\n/gm, '')
          .replaceAll('__BASE__', JSON.stringify(base))
        return [{ tag: 'script', children: code, injectTo: 'head-prepend' }]
      },
    },
  }
}

/**
 * Emits font preloads for first-paint stability and JSPI-guarded low-priority fetch preloads
 * for manifest.json, both boot bundles, and unkernel.wasm so unsupported browsers fetch nothing.
 */
function preloadAssets(): Plugin {
  let config: ResolvedConfig
  return {
    name: 'zshireki:preload-assets',
    apply: 'build',
    configResolved(resolved) {
      config = resolved
    },
    transformIndexHtml: {
      order: 'post',
      handler(_, { bundle }) {
        const tags: HtmlTagDescriptor[] = []

        for (const font of PRELOAD_FONTS) {
          if (existsSync(path.join(config.publicDir, font.file))) {
            tags.push({
              tag: 'link',
              attrs: {
                rel: 'preload',
                as: 'font',
                type: font.type,
                href: config.base + font.file,
                crossorigin: 'anonymous',
              },
              injectTo: 'head',
            })
          }
        }

        const kernel = Object.values(bundle ?? {}).find(
          file => file.type === 'asset' && file.names.includes('unkernel.wasm'),
        )
        const manifestFile = path.join(config.publicDir, 'linux/manifest.json')
        const manifest = existsSync(manifestFile)
          ? JSON.parse(readFileSync(manifestFile, 'utf8')) as DiskManifest
          : undefined
        const linuxFiles = [
          ...manifest ? ['linux/manifest.json'] : [],
          ...manifest?.bootBundle ? [`linux/${manifest.bootBundle.file}`] : [],
          ...manifest?.distro?.bootBundle ? [`linux/${manifest.distro.bootBundle.file}`] : [],
          ...kernel ? [kernel.fileName] : [],
        ]

        if (linuxFiles.length) {
          const urls = linuxFiles.map(file => config.base + file)
          tags.push({
            tag: 'script',
            children: `if (typeof WebAssembly === 'object' && typeof WebAssembly.Suspending === 'function' && typeof WebAssembly.promising === 'function') {
  for (const href of ${JSON.stringify(urls)}) {
    const link = document.createElement('link')
    link.rel = 'preload'
    link.as = 'fetch'
    link.crossOrigin = 'anonymous'
    link.fetchPriority = 'low'
    link.href = href
    document.head.append(link)
  }
}`,
            injectTo: 'head',
          })
        }

        return tags
      },
    },
  }
}

/**
 * Patches @xterm/xterm@6.0.0 lib/xterm.mjs at transform time so reflowing lines
 * below the active cursor does not corrupt cursorY/savedY in inline TUI sessions.
 */
function patchXtermReflow(): Plugin {
  return {
    name: 'zshireki:patch-xterm-reflow',
    enforce: 'pre',
    transform(code, id) {
      const cleanId = id.split('?', 1)[0]
      if (!cleanId.endsWith('/@xterm/xterm/lib/xterm.mjs'))
        return null
      return {
        code: patchXtermReflowSource(code),
        map: null,
      }
    },
  }
}

/**
 * Emits ../install.sh as dist/install and dist/install.sh (no copy kept under public/)
 * and serves the same routes from the dev server.
 */
function publishInstallScript(): Plugin {
  return {
    name: 'zshireki:publish-install-script',
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const route = req.url?.split('?', 1)[0].replace(/^\//, '')
        if (!INSTALL_SCRIPT_ROUTES.some(name => name === route))
          return next()
        res.setHeader('Content-Type', 'text/x-shellscript; charset=utf-8')
        res.end(readFileSync(INSTALL_SCRIPT_SOURCE))
      })
    },
    generateBundle() {
      const source = readFileSync(INSTALL_SCRIPT_SOURCE, 'utf8')
      for (const fileName of INSTALL_SCRIPT_ROUTES)
        this.emitFile({ type: 'asset', fileName, source })
    },
  }
}

/**
 * Guards against .gitignore files inside public/ (copied into dist/) silently hiding
 * self-hosted fonts or assets when peaceiris/actions-gh-pages runs `git add`, and checks
 * that the published installer routes match the repository-root install.sh.
 */
function verifyDistAssets(): Plugin {
  let outDir = 'dist'
  return {
    name: 'zshireki:verify-dist-assets',
    apply: 'build',
    configResolved(resolved) {
      outDir = path.resolve(resolved.root, resolved.build.outDir)
    },
    closeBundle() {
      const checkNoGitignore = (dir: string): void => {
        for (const entry of readdirSync(dir, { withFileTypes: true })) {
          const full = path.join(dir, entry.name)
          if (entry.isDirectory())
            checkNoGitignore(full)
          else if (entry.name === '.gitignore')
            throw new Error(`Unexpected .gitignore inside build output: ${full} (would block gh-pages from publishing sibling assets)`)
        }
      }
      checkNoGitignore(outDir)
      for (const font of PRELOAD_FONTS) {
        const fontPath = path.join(outDir, font.file)
        if (!existsSync(fontPath))
          throw new Error(`Missing required self-hosted font in build output: ${fontPath}`)
      }
      const installScript = readFileSync(INSTALL_SCRIPT_SOURCE, 'utf8')
      for (const route of INSTALL_SCRIPT_ROUTES) {
        const routePath = path.join(outDir, route)
        if (!existsSync(routePath) || readFileSync(routePath, 'utf8') !== installScript)
          throw new Error(`Build output ${routePath} must be a verbatim copy of ${INSTALL_SCRIPT_SOURCE}`)
      }
    },
  }
}

export default defineConfig({
  define: {
    __UNKERNEL_VERSION__: JSON.stringify(unkernelVersion),
    __KERNEL_WASM_BYTES__: JSON.stringify(kernelWasmBytes),
  },
  optimizeDeps: {
    // unkernel locates unkernel.wasm relative to its module URL; @xterm/xterm ships
    // standalone ESM that must flow through zshireki:patch-xterm-reflow in dev mode.
    exclude: ['unkernel', '@xterm/xterm'],
  },
  plugins: [patchXtermReflow(), isolatePage(), preloadAssets(), publishInstallScript(), verifyDistAssets()],
  server: {
    headers: COI_HEADERS,
  },
  preview: {
    headers: COI_HEADERS,
  },
  worker: {
    format: 'es',
  },
  build: {
    target: 'esnext',
    cssCodeSplit: false,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: 'terminal', test: /[\\/]node_modules[\\/](?:@xterm|unkernel)[\\/]/, priority: 2 },
          ],
        },
      },
    },
  },
})
