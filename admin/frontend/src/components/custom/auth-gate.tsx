"use client";

import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { signInUrl } from "@/lib/api";

export function AuthCard({ status, message }: { status: number; message: string }) {
  const router = useRouter();
  const signedOut = status === 401 || status === 403;

  function signIn() {
    window.location.href = signInUrl(
      `${window.location.pathname}${window.location.search}`,
    );
  }

  return (
    <Card className="mx-auto mt-24 max-w-md">
      <CardHeader>
        <CardTitle>{signedOut ? "Kodama platform" : "Platform unreachable"}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {status === 403 ? (
          <p className="text-destructive text-sm">{message}</p>
        ) : signedOut ? (
          <p className="text-muted-foreground text-sm">
            Sign in with a Kodama operator Google account.
          </p>
        ) : (
          <p className="text-destructive text-sm">{message}</p>
        )}
        {signedOut ? (
          <Button type="button" onClick={signIn}>
            Sign in with Google
          </Button>
        ) : null}
        <Button
          variant={signedOut ? "outline" : "default"}
          type="button"
          onClick={() => router.refresh()}
        >
          Retry
        </Button>
      </CardContent>
    </Card>
  );
}
