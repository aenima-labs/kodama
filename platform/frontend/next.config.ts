import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  output: "standalone",
  // next dev otherwise writes AGENTS.md and CLAUDE.md when it sees an agent.
  agentRules: false,
};

export default nextConfig;
