import type { ReactNode } from "react";
import type { Metadata } from "next";
import { Cinzel, Gelasio, IBM_Plex_Mono, Source_Sans_3 } from "next/font/google";

import { DeskShell } from "@/components/custom/desk-shell";
import { loadSession } from "@/lib/session";

import "./globals.css";

// The apps' typefaces (packages/aenima_brand AenimaTypography): Gelasio for
// headings, Source Sans 3 for body, Cinzel for the wordmark. Mono is the
// explainer's IBM Plex Mono.
const sourceSans = Source_Sans_3({
  variable: "--font-source-sans",
  subsets: ["latin"],
});

const gelasio = Gelasio({
  variable: "--font-gelasio",
  subsets: ["latin"],
  weight: ["400", "500", "600", "700"],
});

const cinzel = Cinzel({
  variable: "--font-cinzel",
  subsets: ["latin"],
});

const plexMono = IBM_Plex_Mono({
  variable: "--font-plex-mono",
  subsets: ["latin"],
  weight: ["400", "500", "600"],
});

// Follow the system appearance before first paint, so dark mode does not flash.
const colorScheme = `(() => {
  const media = matchMedia("(prefers-color-scheme: dark)");
  const apply = () => document.documentElement.classList.toggle("dark", media.matches);
  apply();
  media.addEventListener("change", apply);
})();`;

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
      className={`${sourceSans.variable} ${gelasio.variable} ${cinzel.variable} ${plexMono.variable} h-full antialiased`}
      suppressHydrationWarning
    >
      <head>
        <script dangerouslySetInnerHTML={{ __html: colorScheme }} />
      </head>
      <body className="min-h-svh">
        <DeskShell session={session}>{children}</DeskShell>
      </body>
    </html>
  );
}
