import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

const logoDir = fileURLToPath(new URL('../assets/logo', import.meta.url));

// The export page (add-html-export, FR-70): the same components and reducer
// as the dashboard, built from export.html into dist-export/, then inlined
// into one file by scripts/build-export.mjs. The file opens from file://
// with no network (NFR-10), so: one JS chunk (no dynamic imports), one CSS
// file, images as data: URLs, no public dir (fonts fall back to the system
// stack), no module preload.
export default defineConfig({
  esbuild: { jsx: 'automatic', jsxImportSource: 'preact' },
  resolve: { alias: { '@logo': logoDir } },
  publicDir: false,
  build: {
    outDir: 'dist-export',
    emptyOutDir: true,
    target: 'es2022',
    assetsInlineLimit: 1024 * 1024,
    modulePreload: false,
    cssCodeSplit: false,
    sourcemap: false,
    rollupOptions: {
      input: fileURLToPath(new URL('./export.html', import.meta.url)),
      output: { inlineDynamicImports: true },
    },
  },
});
