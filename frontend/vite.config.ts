import fs from 'node:fs';
import { defineConfig } from 'vite';

export default defineConfig({
  root: fs.realpathSync(process.cwd()),
  base: './',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
  },
});
