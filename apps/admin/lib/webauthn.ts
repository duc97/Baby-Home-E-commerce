// WebAuthn by hand: the user service (go-webauthn) sends the options as JSON with every binary field
// base64url-encoded, and parses the browser's answer in the same form.

export function b64urlToBytes(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4);
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function bytesToB64url(buf: ArrayBuffer | Uint8Array): string {
  const bytes = buf instanceof Uint8Array ? buf : new Uint8Array(buf);
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

type Json = Record<string, unknown>;
type Descriptor = { id: string } & Json;

function descriptors(list: unknown) {
  return (list as Descriptor[] | undefined)?.map((d) => ({ ...d, id: b64urlToBytes(d.id) }));
}

/** The `publicKey` of a CredentialCreation JSON, with its binary fields decoded. */
export function creationOptions(options: { publicKey: Json }): PublicKeyCredentialCreationOptions {
  const pk = options.publicKey;
  const user = pk.user as Json & { id: string };
  return {
    ...pk,
    challenge: b64urlToBytes(pk.challenge as string),
    user: { ...user, id: b64urlToBytes(user.id) },
    excludeCredentials: descriptors(pk.excludeCredentials),
  } as unknown as PublicKeyCredentialCreationOptions;
}

/** The `publicKey` of a CredentialAssertion JSON, with its binary fields decoded. */
export function requestOptions(options: { publicKey: Json }): PublicKeyCredentialRequestOptions {
  const pk = options.publicKey;
  return {
    ...pk,
    challenge: b64urlToBytes(pk.challenge as string),
    allowCredentials: descriptors(pk.allowCredentials),
  } as unknown as PublicKeyCredentialRequestOptions;
}

function base(cred: PublicKeyCredential) {
  return {
    id: cred.id,
    rawId: bytesToB64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    clientExtensionResults: cred.getClientExtensionResults(),
  };
}

/** Creates a passkey; the answer is what register/finish takes as `credential`. */
export async function createPasskey(options: { publicKey: Json }) {
  const cred = (await navigator.credentials.create({
    publicKey: creationOptions(options),
  })) as PublicKeyCredential | null;
  if (!cred) throw new Error("no credential");
  const r = cred.response as AuthenticatorAttestationResponse;
  return {
    ...base(cred),
    response: {
      clientDataJSON: bytesToB64url(r.clientDataJSON),
      attestationObject: bytesToB64url(r.attestationObject),
      transports: r.getTransports?.() ?? [],
    },
  };
}

/** Signs in with a discoverable passkey; the answer is what login/finish takes as `credential`. */
export async function getPasskey(options: { publicKey: Json }) {
  const cred = (await navigator.credentials.get({
    publicKey: requestOptions(options),
  })) as PublicKeyCredential | null;
  if (!cred) throw new Error("no credential");
  const r = cred.response as AuthenticatorAssertionResponse;
  return {
    ...base(cred),
    response: {
      clientDataJSON: bytesToB64url(r.clientDataJSON),
      authenticatorData: bytesToB64url(r.authenticatorData),
      signature: bytesToB64url(r.signature),
      userHandle: r.userHandle ? bytesToB64url(r.userHandle) : undefined,
    },
  };
}
