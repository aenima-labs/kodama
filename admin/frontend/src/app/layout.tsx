import type { ReactNode } from "react";
import type { Metadata } from "next";
import { Geist, Geist_Mono } from "next/font/google";

import { DeskShell } from "@/components/custom/desk-shell";
import { loadSession } from "@/lib/session";

import "./globals.css";

const geistSans = Geist({
  variable: "--font-geist-sans",
  subsets: ["latin"],
});

const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

export const metadata: Metadata = {
  title: "Kodama platform",
  description: "Operator desk for the Kodama presence catalog and eval runs",
};

export default async function RootLayout({
  children,
}: {
  children: ReactNode;
}) {
  const session = await loadSession();
  return (
    <html
      lang="en"
      className={`${geistSans.variable} ${geistMono.variable} h-full antialiased`}
    >
      <body className="min-h-svh">
        <DeskShell session={session}>{children}</DeskShell>
      </body>
    </html>
  );
}
