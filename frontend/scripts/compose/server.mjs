// Local page that merges generated screenshots with a diagonal split, as a PNG or mp4.
// Not part of the app build: run with `pnpm --dir frontend compose`.
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { handleVideo } from "./video.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const shotsRoot = path.resolve(here, "../../../showcase/screenshots/generated");
const port = Number(process.env.PORT) || 9334;
const filePattern = /^(.+)-(light|dark)\.(webp|png)$/;

// { "dialogs/export": [{ locale, theme, file }] }
function listShots(dir = shotsRoot, out = {}) {
  if (!fs.existsSync(dir)) {
    return out;
  }
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      listShots(full, out);
      continue;
    }
    const match = entry.name.match(filePattern);
    if (!match) {
      continue;
    }
    const folder = path.relative(shotsRoot, dir).split(path.sep).join("/");
    (out[folder] ??= []).push({ locale: match[1], theme: match[2], file: `${folder}/${entry.name}` });
  }
  return out;
}

function send(res, status, type, body) {
  res.writeHead(status, { "Content-Type": type, "Cache-Control": "no-store" });
  res.end(body);
}

const server = http.createServer((req, res) => {
  const url = new URL(req.url, "http://localhost");
  if (url.pathname === "/") {
    send(res, 200, "text/html; charset=utf-8", fs.readFileSync(path.join(here, "index.html")));
    return;
  }
  if (url.pathname === "/animate.js") {
    send(res, 200, "text/javascript; charset=utf-8", fs.readFileSync(path.join(here, "animate.js")));
    return;
  }
  if (url.pathname.startsWith("/api/video/")) {
    handleVideo(req, res, url).catch((err) => send(res, 500, "text/plain", err.message));
    return;
  }
  if (url.pathname === "/api/shots") {
    send(res, 200, "application/json", JSON.stringify(listShots()));
    return;
  }
  if (url.pathname === "/shot") {
    const file = url.searchParams.get("file");
    // Only files from the listing are served.
    const known = Object.values(listShots()).flat().some((shot) => shot.file === file);
    if (known) {
      const type = file.endsWith(".png") ? "image/png" : "image/webp";
      send(res, 200, type, fs.readFileSync(path.join(shotsRoot, file)));
      return;
    }
  }
  send(res, 404, "text/plain", "not found");
});

server.listen(port, "127.0.0.1", () => {
  console.log(`Screenshot composer: http://localhost:${port}`);
});
