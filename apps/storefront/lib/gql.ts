import { GatewayError, request, type TypedDocumentString } from "@nhabe/api-client";
import { csrfToken, hasSession, refresh, refreshMark } from "@/lib/auth";

// Same-origin: next.config.ts rewrites it to the gateway in dev, Envoy routes it in production.
const GRAPHQL_PATH = "/api/graphql";

function send<R, V>(document: TypedDocumentString<R, V>, variables: V): Promise<R> {
  const token = csrfToken();
  return request(GRAPHQL_PATH, document, variables, {
    credentials: "same-origin",
    headers: token ? { "X-CSRF-Token": token } : undefined,
  });
}

/**
 * Runs a registered document from the browser with the shopper's cookies and CSRF token. An
 * expired access token or a stale CSRF token gets one refresh and one retry; nothing else is retried.
 */
export async function gql<R, V>(document: TypedDocumentString<R, V>, variables: V): Promise<R> {
  const since = refreshMark();
  try {
    return await send(document, variables);
  } catch (e) {
    const stale =
      e instanceof GatewayError && (e.code === "UNAUTHENTICATED" || e.reason === "CSRF");
    if (!stale || !hasSession() || (await refresh(since)) !== "ok") throw e;
    return send(document, variables);
  }
}
