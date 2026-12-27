import path from 'node:path';

import type { NextConfig } from 'next';
import { withSentryConfig } from '@sentry/nextjs';

// Define the base Next.js configuration
const baseConfig: NextConfig = {
  experimental: {
    // Bound build workers on small deployment hosts; unset keeps Next defaults.
    ...(process.env.NEXT_BUILD_CPUS
      ? { cpus: Math.max(1, Math.min(4, Number(process.env.NEXT_BUILD_CPUS) || 1)) }
      : {}),
    optimizePackageImports: ['@tabler/icons-react', '@base-ui/react', 'recharts', 'date-fns']
  },
  // Monorepo: explicitly declare the workspace root so turbopack/webpack do not
  // mis-infer it from the multiple lockfiles (root + apps/web).
  turbopack: {
    root: path.join(__dirname, '../../')
  },
  outputFileTracingRoot: path.join(__dirname, '../../'),
  output: process.env.BUILD_STANDALONE === 'true' ? 'standalone' : undefined,
  compiler: {
    removeConsole: process.env.NODE_ENV === 'production'
  },
  webpack: (config, { isServer }) => {
    if (isServer) {
      config.ignoreWarnings = [
        ...(config.ignoreWarnings || []),
        { module: /@opentelemetry\/instrumentation/ }
      ];
    }
    return config;
  }
};

let configWithPlugins = baseConfig;

// Conditionally enable Sentry only when DSN or org+project is explicitly configured.
const sentryConfigured = Boolean(
  process.env.NEXT_PUBLIC_SENTRY_DSN ||
    (process.env.NEXT_PUBLIC_SENTRY_ORG && process.env.NEXT_PUBLIC_SENTRY_PROJECT)
);
if (!process.env.NEXT_PUBLIC_SENTRY_DISABLED && sentryConfigured) {
  configWithPlugins = withSentryConfig(configWithPlugins, {
    org: process.env.NEXT_PUBLIC_SENTRY_ORG,
    project: process.env.NEXT_PUBLIC_SENTRY_PROJECT,
    // Only print logs for uploading source maps in CI
    silent: !process.env.CI,

    // Upload a larger set of source maps for prettier stack traces (increases build time)
    widenClientFileUpload: true,

    // Route browser requests to Sentry through a Next.js rewrite to circumvent ad-blockers.
    tunnelRoute: '/monitoring',

    // Disable Sentry telemetry
    telemetry: false,

    // Sentry v10: moved under webpack namespace
    webpack: {
      reactComponentAnnotation: {
        enabled: true
      },
      treeshake: {
        removeDebugLogging: true
      }
    },

    // Disable source map upload when org/project are not configured
    sourcemaps: {
      disable: !process.env.NEXT_PUBLIC_SENTRY_ORG || !process.env.NEXT_PUBLIC_SENTRY_PROJECT
    }
  });
}

const nextConfig = configWithPlugins;
export default nextConfig;
