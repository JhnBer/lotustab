import type { ShotCall } from "../catalog";

export const scenario = {
  id: "data",
  shots: [{ id: "table", connectionTint: true }] as (string | ShotCall)[],
};
