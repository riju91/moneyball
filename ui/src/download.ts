import { IS_NATIVE_APP } from "./config";

/** Bytes to base64 (chunked so large exports do not overflow the call stack). */
async function toBase64(blob: Blob): Promise<string> {
  // FileReader rather than blob.arrayBuffer(): it also exists in older iOS web views
  const buffer = await new Promise<ArrayBuffer>((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(r.result as ArrayBuffer);
    r.onerror = () => reject(r.error ?? new Error("Could not read the export"));
    r.readAsArrayBuffer(blob);
  });
  const bytes = new Uint8Array(buffer);
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

/**
 * Hands a file to the user. In a browser this is a normal download. In the Android/iOS apps a
 * web view cannot save blob downloads, so the file is written to the app cache and the system
 * share sheet opens (Save to Files, Drive, email, ...).
 */
export async function saveFile(blob: Blob, filename: string): Promise<void> {
  if (IS_NATIVE_APP) {
    const [{ Filesystem, Directory }, { Share }] = await Promise.all([import("@capacitor/filesystem"), import("@capacitor/share")]);
    const written = await Filesystem.writeFile({ path: filename, data: await toBase64(blob), directory: Directory.Cache });
    try {
      await Share.share({ title: filename, url: written.uri, dialogTitle: "Save or share your export" });
    } finally {
      // the file only exists to be handed to the share sheet: do not leave personal data behind
      void Filesystem.deleteFile({ path: filename, directory: Directory.Cache }).catch(() => {});
    }
    return;
  }
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.style.display = "none";
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
