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
      if (action === "probe") return { backend };
      const bytes = decode(data);
      if (!bytes) return unavailable;
      if (action === "seal" && bytes.length === 32) {
        const tagged = prefix + bytes.toString("base64");
        const wrapped = platform === "linux" ? store.encryptString(tagged) : await store.encryptStringAsync(tagged);
        if (!wrapped.length || wrapped.length > 4096 || (platform === "linux" && wrapped.subarray(0, 3).toString() !== "v11")) return unavailable;
        return { backend, data: wrapped.toString("base64") };
      }
      if (action === "open" && bytes.length <= 4096) {
        if (platform === "linux" && bytes.subarray(0, 3).toString() !== "v11") return unavailable;
        const plain = platform === "linux" ? store.decryptString(bytes) : (await store.decryptStringAsync(bytes)).result;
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
