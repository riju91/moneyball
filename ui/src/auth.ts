/**
 * In-memory basic-auth credentials for the mobile apps. Deliberately never written to
 * localStorage, cookies or the device keystore: closing the app signs you out.
 */
type Listener = () => void;

let header: string | null = null;
const listeners = new Set<Listener>();

export const basicHeader = (user: string, pass: string) => {
  // btoa only handles Latin-1; encode as UTF-8 bytes first so non-ASCII passwords work
  const bytes = new TextEncoder().encode(`${user}:${pass}`);
  let bin = "";
  bytes.forEach((b) => (bin += String.fromCharCode(b)));
  return "Basic " + btoa(bin);
};

export function setCredentials(user: string, pass: string) {
  header = basicHeader(user, pass);
  listeners.forEach((l) => l());
}
export function clearCredentials() {
  header = null;
  listeners.forEach((l) => l());
}
export const authHeader = () => header;
export const isSignedIn = () => header !== null;

/** subscribe to sign-in / sign-out; returns an unsubscribe function */
export function onAuthChange(l: Listener) {
  listeners.add(l);
  return () => { listeners.delete(l); };
}
