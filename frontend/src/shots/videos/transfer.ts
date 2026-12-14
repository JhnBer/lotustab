import type { VideoScenario } from "../video";

const dialog = '[role="dialog"]';

export const scenario: VideoScenario = {
  id: "transfer",
  videos: [
    {
      // Right-click the database in the sidebar, pick three tables, export them.
      id: "export",
      start: { id: "table", connectionTint: true },
      steps: [
        { wait: 700 },
        { click: { role: "button", name: "lotustab", exact: true }, right: true },
        { click: { role: "menuitem", key: "common.export" } },
        { wait: 600 },
        // Starts on "export full database"; turning it off shows the table list.
        { click: "#export-full-db" },
        { wait: 300 },
        // Every table starts selected: clear them with the header checkbox, then pick three.
        { click: { role: "checkbox", in: dialog, nth: 0 } },
        { click: { literal: "orders", in: dialog, exact: true } },
        { click: { literal: "order_items", in: dialog, exact: true } },
        { click: { literal: "products", in: dialog, exact: true } },
        { wait: 300 },
        { click: { role: "button", key: "common.browse", in: dialog } },
        { wait: 500 },
        { click: { role: "button", key: "export.title", in: dialog, exact: true } },
        { waitFor: '[data-sonner-toast]', timeout: 15000 },
        { wait: 2200 },
      ],
    },
    {
      // Right-click the MySQL connection in the rail, choose a dump, import it.
      id: "import",
      start: { id: "table", connectionTint: true },
      steps: [
        { wait: 700 },
        { click: { role: "button", name: "Shop (MySQL)", exact: true }, right: true },
        { click: { role: "menuitem", key: "common.import" } },
        { wait: 600 },
        // The database field is a popover of buttons, not a listbox.
        { click: { role: "button", key: "import.databaseFromFile", in: dialog } },
        { click: { role: "button", name: "shop", exact: true } },
        { wait: 300 },
        { click: { role: "button", key: "common.browse", in: dialog } },
        { wait: 600 },
        { click: { role: "button", key: "import.start", in: dialog, exact: true } },
        { waitFor: '[data-sonner-toast]', timeout: 15000 },
        { wait: 2200 },
      ],
    },
  ],
};
