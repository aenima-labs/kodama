import { cookies } from "next/headers";

import type { Operator } from "@/lib/api";

export type Session =
  | { kind: "in"; operator: Operator }
  | { kind: "out"; status: number; message: string };

function backendOrigin(): string {
  return process.env.BACKEND_URL ?? "http://127.0.0.1:8090";
}

function parseErrorBody(text: string): string {
  try {
    const parsed: unknown = JSON.parse(text);
    if (
      typeof parsed === "object" &&
      parsed !== null &&
      "error" in parsed &&
      typeof parsed.error === "string"
    ) {
      return parsed.error;
    }
  } catch {
    // keep raw body
  }
  return text;
}

export async function loadSession(): Promise<Session> {
  const cookieStore = await cookies();
  const cookieHeader = cookieStore.toString();
  const headers = new Headers();
  if (cookieHeader !== "") {
    headers.set("Cookie", cookieHeader);
  }
  const token = process.env.ADMIN_TOKEN;
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }

  let res: Response;
  try {
    res = await fetch(`${backendOrigin()}/v1/me`, { headers, cache: "no-store" });
  } catch (err: unknown) {
    const detail = err instanceof Error ? err.message : String(err);
    return { kind: "out", status: 0, message: `GET /v1/me: ${detail}` };
  }

  const text = await res.text();
  if (!res.ok) {
    return {
      kind: "out",
      status: res.status,
      message: `GET /v1/me → ${res.status}: ${parseErrorBody(text)}`,
    };
  }
  const operator: unknown = JSON.parse(text);
  if (
    typeof operator !== "object" ||
    operator === null ||
    !("id" in operator) ||
    !("email" in operator) ||
    typeof operator.id !== "string" ||
    typeof operator.email !== "string"
  ) {
    throw new Error("GET /v1/me: response is not an operator");
  }
  return { kind: "in", operator: operator as Operator };
}
