import type { NextConfig } from "next";

// Private monitoring data must never be statically cached across users.
// The App Router pages are dynamic; this config only covers the thin
// same-origin API proxy (no business logic).
const nextConfig: NextConfig = {
  poweredByHeader: false,
  reactStrictMode: true,
  // Output a Node server (T010 chooses hosting). Not a static S3 export.
  output: "standalone",
  experimental: {
    agentUpgrade: "security",
  },
};

export default nextConfig;
