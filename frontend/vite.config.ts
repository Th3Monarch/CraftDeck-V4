import fs from 'node:fs';
import { defineConfig } from 'vite';

export default defineConfig({
  root: fs.realpathSync(process.cwd()),
  base: './',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes('node_modules')) {
            return 'vendor';
          }
          if (id.includes('/src/i18n/locales/') || id.includes('\\src\\i18n\\locales\\')) {
            return 'locales';
          }
        },
      },
    },
  },
});
