import type { ShotCall } from "../catalog";

export const scenario = {
  id: "ssh",
  shots: [{ id: "host-key", connectionTint: true }] as (string | ShotCall)[],
};
