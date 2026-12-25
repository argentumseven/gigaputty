import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

/** The older font files are never used by the web views this runs in. */
const onlyWoff2 = { name: 'only-woff2', enforce: 'pre' as const, transform: (code: string, id: string) => (/@fontsource.*\.css/.test(id) ? code.replace(/,\s*url\([^)]*\.woff\)\s*format\(['"]woff['"]\)/g, '') : undefined) };

/**
 * The window shows what foreign servers send and can call everything the
 * program can do. So it runs no script and talks to no address but its own.
 * xterm.js writes style elements.
 */
const policy = "default-src 'none'; script-src 'self'; worker-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self' data:; img-src 'self' data: blob:; connect-src 'self'; base-uri 'none'; form-action 'none'";
const strict = { name: 'policy', apply: 'build' as const, transformIndexHtml: () => [{ tag: 'meta', attrs: { 'http-equiv': 'Content-Security-Policy', content: policy }, injectTo: 'head-prepend' as const }] };

export default defineConfig({
  plugins: [onlyWoff2, strict, react()],
  base: './',
  build: { target: 'es2022', chunkSizeWarningLimit: 2000 },
  worker: { format: 'es' },
});
