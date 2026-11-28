import type { NextConfig } from "next";

// The Go API (backend/) serves everything under /api. BACKEND_URL is read at
// build time for the standalone output (see Dockerfile build args).
const BACKEND_URL = (process.env.BACKEND_URL || "http://localhost:8080").replace(
  /\/$/,
  "",
);

const nextConfig: NextConfig = {
  output: "standalone",
  trailingSlash: false,
  async rewrites() {
    return [{ source: "/api/:path*", destination: `${BACKEND_URL}/api/:path*` }];
  },
};

export default nextConfig;
