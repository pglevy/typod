import { defineConfig } from 'vite';

export default defineConfig({
  base: '/',
  server: {
    // The Go server provides the podcast data.
    proxy: { '/data': 'http://localhost:3000' },
  },
});
