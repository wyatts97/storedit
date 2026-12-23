// Passkeys, as far as the browser goes. The server does the checking: internal/server/passkey.go.
import { api, type User } from "./api.ts";

const toBytes = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
const toText = (b: ArrayBuffer) => btoa(String.fromCharCode(...new Uint8Array(b)));

/** Browsers want a name with https in front, or localhost. An IP address is not a name. */
export const passkeysWork = () => isSecureContext && typeof PublicKeyCredential === "function" && !/^[\d.]+$|:/.test(location.hostname);

const LONG = 4 * 60_000; // the server waits a little longer

/** What went wrong, in words. Browsers do not say whether someone cancelled or was too slow. */
function plain(e: unknown): Error {
  const name = (e as Error).name;
  if (name === "NotAllowedError" || name === "AbortError") return new Error("That was cancelled, or took too long.");
  if (name === "InvalidStateError") return new Error("This device has a passkey for your account already.");
  if (name === "NotSupportedError" || name === "ConstraintError") return new Error("This device cannot make a passkey. Set up a screen lock on it first.");
  return e as Error;
}

export async function addPasskey(password: string, name: string) {
  const { challenge, user, have } = await api.newPasskey(password);
  const made = await navigator.credentials.create({ publicKey: {
    challenge: toBytes(challenge), rp: { name: "Storedit" }, user: { id: toBytes(user), name, displayName: name }, timeout: LONG, attestation: "none",
    pubKeyCredParams: [{ type: "public-key", alg: -7 }, { type: "public-key", alg: -257 }],
    authenticatorSelection: { residentKey: "required", requireResidentKey: true, userVerification: "required" },
    excludeCredentials: have.map((id) => ({ type: "public-key", id: toBytes(id) })),
  } }).catch((e) => { throw plain(e); }) as PublicKeyCredential;
  const r = made.response as AuthenticatorAttestationResponse, key = r.getPublicKey?.();
  if (!key) throw new Error("This browser is too old for passkeys.");
  await api.addPasskey({ client: toText(r.clientDataJSON), data: toText(r.getAuthenticatorData()), key: toText(key) });
}

export async function signInWithPasskey(): Promise<User> {
  const { challenge } = await api.passkeyStart();
  const got = await navigator.credentials.get({ publicKey: { challenge: toBytes(challenge), userVerification: "required", timeout: LONG } }).catch((e) => { throw plain(e); }) as PublicKeyCredential;
  const r = got.response as AuthenticatorAssertionResponse;
  return (await api.passkeyIn({ id: toText(got.rawId), client: toText(r.clientDataJSON), data: toText(r.authenticatorData), signature: toText(r.signature) })).user!;
}
