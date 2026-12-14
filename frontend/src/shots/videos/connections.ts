import type { VideoScenario } from "../video";

/** Made-up hosts and users: these videos are published. */
export const scenario: VideoScenario = {
  id: "connections",
  videos: [
    {
      // New MySQL connection behind an SSH tunnel with a jump host; test, then save.
      id: "new",
      start: "connections",
      steps: [
        { wait: 700 },
        { click: { role: "button", key: "connections.new", nth: 0 } },
        { wait: 500 },
        { type: "#connection-name", text: "Shop production" },
        { click: 'button[title="green"]' },
        { pick: "#connection-driver", option: "MySQL" },
        { type: "#host", text: "db.internal", replace: true },
        { type: "#user", text: "shop_app" },
        { type: "#password", text: "correct-horse" },
        { type: "#database", text: "shop" },
        { click: "#ssh-enabled" },
        { wait: 300 },
        { type: "#ssh-host", text: "bastion.example.com" },
        { type: "#ssh-user", text: "deploy" },
        { type: "#ssh-key", text: "~/.ssh/id_ed25519" },
        { click: "#ssh-jump-enabled" },
        { wait: 300 },
        { type: "#sshJump-host", text: "jump.example.com" },
        // Auth list order: key file, user and password, agent.
        { pick: "#sshJump-auth", option: 2 },
        { type: "#sshJump-user", text: "deploy" },
        { wait: 300 },
        { click: { role: "button", key: "common.test", exact: true } },
        { waitFor: '[data-sonner-toast]', timeout: 10000 },
        { wait: 1200 },
        { click: { role: "button", key: "common.save", exact: true } },
        { wait: 2400 },
      ],
    },
  ],
};
