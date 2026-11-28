import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';
import { profileConfig } from '../../../vitest.config.ts';

export default defineConfig(({ mode }) => ({
  ...profileConfig(mode, 'test/fixtures/conformance-skipped'),
  root: fileURLToPath(new URL('../../../', import.meta.url)),
}));
