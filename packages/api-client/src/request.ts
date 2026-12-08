import type { TypedDocumentString } from './generated/graphql'

/** A request the gateway did not answer with data. `code` is its extensions.code, else UNREACHABLE, TIMEOUT (the caller's signal fired) or BAD_RESPONSE. */
export class GatewayError extends Error {
  readonly code: string
  readonly status: number
  /** Seconds, from Retry-After on a 429. */
  readonly retryAfter?: number
  /** extensions.reason, e.g. TOKEN_EXPIRED or CSRF: what the browser must do before retrying. */
  readonly reason?: string

  constructor(code: string, status: number, retryAfter?: number, options?: ErrorOptions & { reason?: string }) {
    super(code, options)
    this.code = code
    this.status = status
    this.retryAfter = retryAfter
    this.reason = options?.reason
  }
}

interface Body<R> {
  data?: R | null
  errors?: { extensions?: { code?: string; reason?: string } }[]
}

/**
 * Runs a registered document: only its hash goes over the wire (Apollo's persisted-query format),
 * never its text. Any GraphQL error throws: the catalog queries are all or nothing.
 */
export async function request<R, V>(
  url: string,
  document: TypedDocumentString<R, V>,
  variables: V,
  init: Omit<RequestInit, 'headers'> & { headers?: Record<string, string> } = {},
): Promise<R> {
  const hash: unknown = document.__meta__?.hash
  if (typeof hash !== 'string') throw new TypeError('document has no hash: run `pnpm generate` in packages/api-client')

  let res: Response
  let text: string
  try {
    res = await fetch(url, {
      ...init,
      method: 'POST',
      headers: { ...init.headers, 'Content-Type': 'application/json' },
      body: JSON.stringify({ variables, extensions: { persistedQuery: { version: 1, sha256Hash: hash } } }),
    })
    text = await res.text() // inside the try: a signal firing mid-body is a timeout, not a bad body
  } catch (cause) {
    const timeout = cause instanceof Error && cause.name === 'TimeoutError'
    throw new GatewayError(timeout ? 'TIMEOUT' : 'UNREACHABLE', 0, undefined, { cause })
  }

  let body: Body<R> | null = null
  try {
    body = JSON.parse(text)
  } catch {} // not JSON (a proxy's error page): the status says what happened
  if (res.ok && body?.data && !body.errors?.length) return body.data
  throw new GatewayError(
    body?.errors?.[0]?.extensions?.code ?? 'BAD_RESPONSE',
    res.status,
    Number(res.headers.get('Retry-After')) || undefined, // seconds only: an HTTP-date is ignored
    { reason: body?.errors?.[0]?.extensions?.reason },
  )
}
