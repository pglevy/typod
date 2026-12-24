import { defineConfig } from 'vitest/config';

export default defineConfig({
  test: {
    include: ['src/**/*.test.ts'],
    // Newer versions of Node have their own localStorage, which would be used
    // in place of jsdom's.
    execArgv: ['--no-experimental-webstorage'],
  },
});
