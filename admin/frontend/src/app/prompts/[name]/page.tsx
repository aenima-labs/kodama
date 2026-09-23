"use client";

import { use } from "react";

import { PromptEditor } from "@/components/custom/prompt-editor";

export default function Page({ params }: { params: Promise<{ name: string }> }) {
  const { name } = use(params);
  return <PromptEditor name={decodeURIComponent(name)} />;
}
