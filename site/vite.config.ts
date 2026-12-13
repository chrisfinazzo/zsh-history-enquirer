import type { Plugin, ResolvedConfig } from 'vite'
import type { DiskManifest } from './src/runtime/disk'
import { existsSync, readFileSync, statSync } from 'node:fs'
import { createRequire } from 'node:module'
import path from 'node:path'
import { defineConfig } from 'vite'

const require = createRequire(import.meta.url)
const { version: unkernelVersion } = require('unkernel/package.json') as { version: string }
const kernelWasmBytes = statSync(require.resolve('unkernel/unkernel.wasm')).size

const COI_HEADERS = {
  'Cross-Origin-Opener-Policy': 'same-origin',
  'Cross-Origin-Embedder-Policy': 'require-corp',
} as const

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
 * Adds low-priority fetch preloads for manifest.json, boot bundles, and unkernel.wasm in production
 * builds (guarded by WebAssembly JSPI feature detection so unsupported browsers download nothing).
 */
function preloadLinux(): Plugin {
  let config: ResolvedConfig
  return {
    name: 'zshireki:preload-linux',
    apply: 'build',
    configResolved(resolved) {
      config = resolved
    },
    transformIndexHtml: {
      order: 'post',
      handler(_, { bundle }) {
        const kernel = Object.values(bundle ?? {}).find(
          file => file.type === 'asset' && file.names.includes('unkernel.wasm'),
        )
        const manifestFile = path.join(config.publicDir, 'linux/manifest.json')
        const manifest = existsSync(manifestFile)
          ? JSON.parse(readFileSync(manifestFile, 'utf8')) as DiskManifest
          : undefined
        const files = [
          ...manifest ? ['linux/manifest.json'] : [],
          ...manifest?.bootBundle ? [`linux/${manifest.bootBundle.file}`] : [],
          ...manifest?.distro?.bootBundle ? [`linux/${manifest.distro.bootBundle.file}`] : [],
          ...kernel ? [kernel.fileName] : [],
        ]
        if (!files.length)
          return []

        const urls = files.map(file => config.base + file)
        return [{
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
        }]
      },
    },
  }
}

export default defineConfig({
  define: {
    __UNKERNEL_VERSION__: JSON.stringify(unkernelVersion),
    __KERNEL_WASM_BYTES__: JSON.stringify(kernelWasmBytes),
  },
  optimizeDeps: {
    // unkernel locates unkernel.wasm relative to its module URL; pre-bundling breaks that resolution.
    exclude: ['unkernel'],
  },
  plugins: [isolatePage(), preloadLinux()],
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
