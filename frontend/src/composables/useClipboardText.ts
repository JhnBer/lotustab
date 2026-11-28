import { Clipboard } from "@wailsio/runtime";

export async function writeClipboard(text: string): Promise<boolean> {
  try {
    await Clipboard.SetText(text);
    return true;
  } catch {
    return false;
  }
}

export function useClipboardText() {
  return { writeClipboard };
}
