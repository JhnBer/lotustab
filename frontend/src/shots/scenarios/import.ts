import type { ShotCall } from "../catalog";

export const scenario = {
  id: "import",
  shots: [
    { id: "import", connectionTint: true },
    { id: "import-running", connectionTint: true },
    { id: "import-errors", connectionTint: true },
  ] as (string | ShotCall)[],
};
