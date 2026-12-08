// Liveness for the container healthcheck: the Node server answers. Deliberately no gateway call,
// so a backend outage does not restart every storefront. Not under /api, which goes to the gateway.
export const dynamic = "force-dynamic";

export function GET() {
  return new Response("ok", { headers: { "Cache-Control": "no-store" } });
}
