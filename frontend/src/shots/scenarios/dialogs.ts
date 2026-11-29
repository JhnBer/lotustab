import type { ShotCall } from "../catalog";

export const scenario = {
  id: "dialogs",
  shots: [
    { id: "connection", connectionTint: true },
    {
      id: "export",
      database: "lotustab",
      tables: ["public.products", "public.orders"],
      connectionTint: true,
    },
  ] as (string | ShotCall)[],
};
