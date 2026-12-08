// Liveness for the container healthcheck: the Node server answers. Deliberately no gateway call,
// so a backend outage does not restart the admin app. Served at /admin/healthz (basePath).
export const dynamic = "force-dynamic";

export function GET() {
  return new Response("ok", { headers: { "Cache-Control": "no-store" } });
}
