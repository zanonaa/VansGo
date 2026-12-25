import { defineConfig } from "vitest/config";
import { resolve } from "path";
import { fileURLToPath } from "url";
import { jsxInJs } from "../vite.config.js";

const __dirname = fileURLToPath(new URL(".", import.meta.url));

// JSX lives in .js files under src/ (App Router convention). Without this
// plugin no test could import a component — which is why "render" bugs like
// a dead identifier in a useMemo deps array only surfaced for the user.
export default defineConfig({
  plugins: [jsxInJs()],
  test: {
    environment: "node",
    globals: true,
    include: ["**/*.test.js"],
    // Don't scan nested agent/git worktrees — they carry their own copies of
    // tests but lack the root dependency context.
    exclude: ["**/node_modules/**", "**/.claude/**", "**/.git/**", "**/dist/**", "**/all-endpoints-robust.test.js"],
    maxConcurrency: 10,
    testTimeout: 15000,
    // Hooks re-import modules (vi.resetModules + dynamic import) and some suites
    // spawn real child processes; the 10s default is not enough under 10-way
    // parallelism, which showed up as flaky hook timeouts in xai-oauth-service
    // and spawn races in devin-cli-executor.
    hookTimeout: 30000,
    pool: "threads",
    // Suppress noisy console output from handlers under test
    silent: false,
    env: {
      API_KEY_SECRET: "test-api-key-secret-for-ci-only",
    },
  },
  resolve: {
    // Use array form so subpath aliases (e.g. "@/lib/db/index.js") resolve correctly.
    alias: [
      { find: /^@\//, replacement: resolve(__dirname, "../src") + "/" },
    ],
  },
});
