import type { Profile } from "@/lib/wails";
import { asRecord } from "@/lib/utils";

/** Matches the query against name, host, and database (when the profile has one). */
export function filterProfiles(profiles: Profile[], query: string): Profile[] {
  const q = query.trim().toLowerCase();
  if (!q) {
    return profiles;
  }
  return profiles.filter((profile) => {
    const params = asRecord(profile.params);
    return [profile.name, params.host, params.database].some((value) => value?.toLowerCase().includes(q));
  });
}
