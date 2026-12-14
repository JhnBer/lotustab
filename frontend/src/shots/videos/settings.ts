import type { VideoContext, VideoScenario } from "../video";

/** Japanese everywhere except in the Japanese video, which switches to English. */
const other = ({ locale }: VideoContext) => (locale === "ja" ? "en" : "ja");

export const scenario: VideoScenario = {
  id: "settings",
  videos: [
    {
      // Switch the language and the theme, then back, so the video loops.
      id: "language",
      start: "settings",
      steps: [
        { wait: 700 },
        { pick: "#settings-language", option: (ctx) => ctx.localeName(other(ctx)) },
        { wait: 1200 },
        // Theme list order: light, dark, system.
        { pick: "#settings-theme", option: ({ theme }) => (theme === "light" ? 1 : 0) },
        { wait: 1200 },
        { pick: "#settings-language", option: (ctx) => ctx.localeName(ctx.locale) },
        { wait: 900 },
        { pick: "#settings-theme", option: ({ theme }) => (theme === "light" ? 0 : 1) },
        { wait: 1000 },
      ],
    },
  ],
};
