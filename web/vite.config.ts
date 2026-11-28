import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

const logoDir = fileURLToPath(new URL('../assets/logo', import.meta.url));

// The bundle is embedded in the Go binary and served under a strict CSP
// (ARCHITECTURE §11): no inline scripts or styles, no data: URLs, no remote
// assets. Settings below keep Vite's output inside those rules.
export default defineConfig({
  // Preact's automatic JSX runtime through esbuild; no Babel preset needed.
  esbuild: { jsx: 'automatic', jsxImportSource: 'preact' },
  resolve: {
    // Logo files are used unchanged from assets/logo (docs/LOGO.md).
    alias: { '@logo': logoDir },
  },
  server: {
    host: '127.0.0.1',
    fs: { allow: ['.', logoDir] },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    // Inlined assets become data: URLs, which the CSP (default-src 'self') blocks.
    assetsInlineLimit: 0,
    // The polyfill is unnecessary on ES2022 browsers and would add bytes.
    modulePreload: { polyfill: false },
    cssCodeSplit: false,
    sourcemap: false,
  },
  test: {
    environment: 'happy-dom',
    include: ['src/**/*.test.{ts,tsx}', 'scripts/**/*.test.{ts,mjs}'],
    setupFiles: ['src/test/setup.ts'],
    restoreMocks: true,
  },
});
