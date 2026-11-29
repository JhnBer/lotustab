import type { Profile } from "@/lib/wails";

type Opener = (profile: Profile) => void;

let opener: Opener | null = null;

export function registerConnectionOpener(fn: Opener) {
  opener = fn;
}

export function connectionOpenerReady(): boolean {
  return opener != null;
}

export function openConnectionEdit(profile: Profile) {
  if (!opener) {
    throw new Error("connection dialog is not mounted");
  }
  opener(profile);
}
