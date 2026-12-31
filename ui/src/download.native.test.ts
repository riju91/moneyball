import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("./config", () => ({ IS_NATIVE_APP: true, API_ORIGIN: "https://x.test", REQUEST_TIMEOUT_MS: 1000 }));
const writeFile = vi.fn().mockResolvedValue({ uri: "file:///cache/export.csv" });
const deleteFile = vi.fn().mockResolvedValue(undefined);
const share = vi.fn().mockResolvedValue({});
vi.mock("@capacitor/filesystem", () => ({ Directory: { Cache: "CACHE" }, Filesystem: { writeFile: (a: unknown) => writeFile(a), deleteFile: (a: unknown) => deleteFile(a) } }));
vi.mock("@capacitor/share", () => ({ Share: { share: (a: unknown) => share(a) } }));

afterEach(() => vi.clearAllMocks());

describe("saveFile inside the Android/iOS app", () => {
  it("writes the exact bytes (including the BOM) to the cache, opens the share sheet, then deletes the file", async () => {
    const { saveFile } = await import("./download");
    const bytes = new Uint8Array([0xef, 0xbb, 0xbf, 0x49, 0x44, 0x0a, 0xe2, 0x82, 0xb9]); // BOM, "ID\n", ₹
    await saveFile(new Blob([bytes], { type: "text/csv" }), "moneyball-expenses-x.csv");
    const { data, path, directory } = writeFile.mock.calls[0][0];
    expect(path).toBe("moneyball-expenses-x.csv");
    expect(directory).toBe("CACHE");
    expect(Array.from(Uint8Array.from(atob(data), (c) => c.charCodeAt(0)))).toEqual(Array.from(bytes)); // lossless
    expect(share).toHaveBeenCalledWith(expect.objectContaining({ url: "file:///cache/export.csv", title: "moneyball-expenses-x.csv" }));
    await vi.waitFor(() => expect(deleteFile).toHaveBeenCalledWith({ path: "moneyball-expenses-x.csv", directory: "CACHE" }));
  });

  it("still removes the temporary file when sharing is cancelled or fails", async () => {
    const { saveFile } = await import("./download");
    share.mockRejectedValueOnce(new Error("Share canceled"));
    await expect(saveFile(new Blob(["x"]), "f.csv")).rejects.toThrow("Share canceled");
    await vi.waitFor(() => expect(deleteFile).toHaveBeenCalled());
  });

  it("handles files larger than one base64 chunk", async () => {
    const { saveFile } = await import("./download");
    const big = new Uint8Array(100_000).map((_, i) => i % 251);
    await saveFile(new Blob([big]), "big.csv");
    const out = Uint8Array.from(atob(writeFile.mock.calls[0][0].data), (c) => c.charCodeAt(0));
    expect(out.length).toBe(big.length);
    expect(out[99_999]).toBe(big[99_999]);
  });
});
