import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

/** The older font files are never used by the web views this runs in. */
const onlyWoff2 = { name: 'only-woff2', enforce: 'pre' as const, transform: (code: string, id: string) => (/@fontsource.*\.css/.test(id) ? code.replace(/,\s*url\([^)]*\.woff\)\s*format\(['"]woff['"]\)/g, '') : undefined) };

export default defineConfig({
  plugins: [onlyWoff2, react()],
  base: './',
  build: { target: 'es2022', chunkSizeWarningLimit: 2000 },
  worker: { format: 'es' },
});
