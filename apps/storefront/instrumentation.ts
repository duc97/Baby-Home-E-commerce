// Runs once when the server starts. In production a bad setting would not fail until a page
// renders (or, for the edge secret, would silently make every shopper share one rate-limit
// bucket); this refuses to start instead, so a bad deploy is caught by its health check.
export async function register() {
  if (process.env.NODE_ENV === "production" && process.env.NEXT_RUNTIME === "nodejs") {
    (await import("./instrumentation-node")).checkSettings(); // own file: node:fs must stay out of the Edge build
  }
}

// One JSON line per server error, joined to the page the shopper saw by `digest` (error.tsx shows
// it). The query string, headers and IP are left out on purpose: they can identify a shopper.
export function onRequestError(
  err: unknown,
  request: { path: string },
  context: { routePath: string },
) {
  const e = (typeof err === "object" && err !== null ? err : {}) as {
    digest?: string;
    name?: string;
    code?: string;
    status?: number;
  };
  console.error(
    JSON.stringify({
      msg: "request error",
      digest: e.digest,
      path: request.path.split("?")[0].slice(0, 200),
      route: context.routePath,
      error: e.name,
      code: e.code,
      status: e.status,
    }),
  );
}
