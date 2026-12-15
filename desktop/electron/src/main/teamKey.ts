import { randomBytes } from "node:crypto";
import type { SafeStorage } from "electron";
import type { HostCall } from "./hostCalls.js";

type KeyStore = Pick<SafeStorage, "getSelectedStorageBackend" | "isEncryptionAvailable" |
  "isAsyncEncryptionAvailable" | "encryptStringAsync" | "decryptStringAsync" | "encryptString" | "decryptString">;

const prefix = "deepzora-team-key-v1:";
const unavailable = { backend: "unavailable" } as const;

function decode(data: unknown): Buffer | undefined {
  if (typeof data !== "string" || !data.length || data.length > 8192) return;
  const bytes = Buffer.from(data, "base64");
  return bytes.toString("base64") === data ? bytes : undefined;
}

// Only the private service-to-main channel has this method. Wrap a random
// 256-bit data key, never a user secret or an arbitrary renderer-supplied string.
export function teamKeyHost(store: KeyStore, platform = process.platform): HostCall {
  const valid = (bytes: Buffer) => bytes.length > 0 && bytes.length <= 4096 &&
    (platform !== "linux" || bytes.subarray(0, 3).toString() === "v11");
  const seal = (text: string) => platform === "linux" ? store.encryptString(text) : store.encryptStringAsync(text);
  const open = async (bytes: Buffer) => platform === "linux" ? store.decryptString(bytes) : (await store.decryptStringAsync(bytes)).result;
  return async ({ action, data }) => {
    try {
      let backend: string;
      if (platform === "linux") {
        // Only the synchronous API identifies the selected provider. Never
        // accept basic_text, unknown providers, or the async Linux fallback.
        if (!store.isEncryptionAvailable()) return unavailable;
        const selected = store.getSelectedStorageBackend();
        if (!["gnome_libsecret", "kwallet", "kwallet5", "kwallet6"].includes(selected)) return unavailable;
        backend = selected === "gnome_libsecret" ? "secret_service" : "kwallet";
      } else if ((platform === "darwin" || platform === "win32") && await store.isAsyncEncryptionAvailable()) {
        backend = platform === "darwin" ? "keychain" : "dpapi";
      } else {
        return unavailable;
      }
      if (action === "probe") {
        // An available native API may still reject the first Keychain write.
        // Probe both operations with a disposable value before offering storage.
        const sample = "deepzora-team-probe:" + randomBytes(32).toString("base64");
        const wrapped = await seal(sample);
        if (!valid(wrapped) || await open(wrapped) !== sample) return unavailable;
        return { backend };
      }
      const bytes = decode(data);
      if (!bytes) return unavailable;
      if (action === "seal" && bytes.length === 32) {
        const tagged = prefix + bytes.toString("base64");
        const wrapped = await seal(tagged);
        if (!valid(wrapped)) return unavailable;
        return { backend, data: wrapped.toString("base64") };
      }
      if (action === "open" && valid(bytes)) {
        const plain = await open(bytes);
        const key = plain.startsWith(prefix) && decode(plain.slice(prefix.length));
        if (key && key.length === 32) return { backend, data: key.toString("base64") };
      }
      return unavailable;
    } catch {
      // Neither native error text nor failed input may reach service logs.
      return unavailable;
    }
  };
}
