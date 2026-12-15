import { test } from "node:test";
import assert from "node:assert/strict";
import { teamKeyHost } from "./teamKey.js";

function fixture() {
  const data = Buffer.alloc(32, 83).toString("base64");
  const store: Parameters<typeof teamKeyHost>[0] = {
    isAsyncEncryptionAvailable: async () => true,
    isEncryptionAvailable: () => true,
    getSelectedStorageBackend: () => "gnome_libsecret",
    encryptStringAsync: async (s) => Buffer.from("os" + s),
    decryptStringAsync: async (b) => ({ result: b.subarray(2).toString(), shouldReEncrypt: false }),
    encryptString: (s) => Buffer.from("v11" + s),
    decryptString: (b) => b.subarray(3).toString(),
  };
  return { store, data };
}

test("Team wraps only tagged 256-bit keys, never decrypts arbitrary app data", async () => {
  for (const platform of ["darwin", "win32", "linux"] as const) {
    const { store, data } = fixture();
    const host = teamKeyHost(store, platform);
    const backend = ({ darwin: "keychain", win32: "dpapi", linux: "secret_service" })[platform];
    assert.deepEqual(await host({ action: "probe" }), { backend });
    const sealed = await host({ action: "seal", data }) as { data: string };
    assert.notEqual(sealed.data, data);
    assert.deepEqual(await host({ action: "open", data: sealed.data }), { backend, data });
    for (const malformed of ["bad", " ".repeat(32), data + "\n", "A".repeat(9000)]) {
      assert.deepEqual(await host({ action: "seal", data: malformed }), { backend: "unavailable" });
    }
    assert.deepEqual(await host({ action: "open", data: Buffer.from("v11" + data).toString("base64") }), { backend: "unavailable" });
  }
});

test("Linux refuses weak, unavailable and future providers and fallback ciphertext", async () => {
  const { store, data } = fixture();
  const host = teamKeyHost(store, "linux");
  for (const selected of ["basic_text", "unknown"] as const) {
    store.getSelectedStorageBackend = () => selected;
    assert.deepEqual(await host({ action: "seal", data }), { backend: "unavailable" });
  }
  store.getSelectedStorageBackend = () => "kwallet6";
  assert.deepEqual(await host({ action: "probe" }), { backend: "kwallet" });
  store.encryptString = (s) => Buffer.from("v10" + s);
  assert.deepEqual(await host({ action: "seal", data }), { backend: "unavailable" });
  store.isEncryptionAvailable = () => false;
  assert.deepEqual(await host({ action: "probe" }), { backend: "unavailable" });
});

test("locked storage and user denials return no exception data or key bytes", async () => {
  const { store, data } = fixture();
  const host = teamKeyHost(store, "darwin");
  store.encryptStringAsync = async () => { throw new Error("denied " + data); };
  assert.deepEqual(await host({ action: "probe" }), { backend: "unavailable" });
  assert.deepEqual(await host({ action: "seal", data }), { backend: "unavailable" });
  store.isAsyncEncryptionAvailable = async () => false;
  assert.deepEqual(await host({ action: "probe" }), { backend: "unavailable" });
});

test("a positive availability flag must pass a fresh round trip on every retry", async () => {
  for (const platform of ["darwin", "win32", "linux"] as const) {
    const { store } = fixture();
    const host = teamKeyHost(store,platform);
    const original={ ...store };
    store.decryptString = () => "unrelated";
    store.decryptStringAsync = async () => ({result:"unrelated",shouldReEncrypt:false});
    assert.deepEqual(await host({action:"probe"}), {backend:"unavailable"});
    Object.assign(store,original);
    const result = await host({action:"probe"}) as {backend:string};
    assert.notEqual(result.backend,"unavailable");
    assert.deepEqual(Object.keys(result),["backend"],"a probe returns only the backend");
  }
});
