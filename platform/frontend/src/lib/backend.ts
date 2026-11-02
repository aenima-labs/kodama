const HOP_BY_HOP = new Set([
  "connection",
  "keep-alive",
  "proxy-authenticate",
  "proxy-authorization",
  "te",
  "trailers",
  "transfer-encoding",
  "upgrade",
]);

// The Go catalog API. In the kodama-platform container it runs next to Next on
// :8090; locally it is the `platform` compose service on the same port.
export function backendOrigin(): string {
  return process.env.BACKEND_URL ?? "http://127.0.0.1:8090";
}

export async function proxyToBackend(req: Request): Promise<Response> {
  const incoming = new URL(req.url);
  const target = new URL(incoming.pathname + incoming.search, backendOrigin());
  const headers = new Headers(req.headers);
  headers.delete("host");
  const token = process.env.ADMIN_TOKEN;
  if (token && !headers.get("authorization")) {
    headers.set("Authorization", `Bearer ${token}`);
  }
  const init: RequestInit & { duplex?: "half" } = {
    method: req.method,
    headers,
    redirect: "manual",
  };
  if (req.method !== "GET" && req.method !== "HEAD") {
    init.body = req.body;
    init.duplex = "half";
  }
  const res = await fetch(target, init);
  const out = new Headers();
  res.headers.forEach((value, key) => {
    if (HOP_BY_HOP.has(key.toLowerCase())) {
      return;
    }
    out.append(key, value);
  });
  return new Response(res.body, { status: res.status, headers: out });
}

export const proxyHandlers = {
  GET: proxyToBackend,
  POST: proxyToBackend,
  PUT: proxyToBackend,
  PATCH: proxyToBackend,
  DELETE: proxyToBackend,
  HEAD: proxyToBackend,
};
