// Local page that merges generated screenshots and videos with a diagonal split, as a PNG or mp4.
// Not part of the app build: run with `pnpm --dir frontend compose`.
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { handleVideo } from "./video.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const shotsRoot = path.resolve(here, "../../../showcase/screenshots/generated");
const videosRoot = path.resolve(here, "../../../showcase/videos/generated");
const port = Number(process.env.PORT) || 9334;
const filePattern = /^(.+)-(light|dark)\.(webp|png|mp4)$/;
/** Videos are listed under this folder prefix, and their files under this file prefix. */
const VIDEO_FOLDER = "video/";

// { "dialogs/export": [{ locale, theme, file, kind }], "video/transfer/import": [...] }
function listShots(root = shotsRoot, prefix = "", dir = root, out = {}) {
  if (!fs.existsSync(dir)) {
    return out;
  }
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      listShots(root, prefix, full, out);
      continue;
    }
    const match = entry.name.match(filePattern);
    if (!match) {
      continue;
    }
    const folder = prefix + path.relative(root, dir).split(path.sep).join("/");
    const kind = match[3] === "mp4" ? "video" : "image";
    (out[folder] ??= []).push({ locale: match[1], theme: match[2], file: `${folder}/${entry.name}`, kind });
  }
  return out;
}

function listAll() {
  return listShots(videosRoot, VIDEO_FOLDER, videosRoot, listShots());
}

/** Disk path of a listed file. */
function filePath(file) {
  return file.startsWith(VIDEO_FOLDER)
    ? path.join(videosRoot, file.slice(VIDEO_FOLDER.length))
    : path.join(shotsRoot, file);
}

const TYPES = { ".png": "image/png", ".webp": "image/webp", ".mp4": "video/mp4" };

/** Videos need byte ranges, or the browser cannot seek in them. */
function sendFile(req, res, full) {
  const size = fs.statSync(full).size;
  const type = TYPES[path.extname(full)] ?? "application/octet-stream";
  const range = /^bytes=(\d*)-(\d*)$/.exec(req.headers.range ?? "");
  if (!range) {
    res.writeHead(200, { "Content-Type": type, "Content-Length": size, "Accept-Ranges": "bytes", "Cache-Control": "no-store" });
    fs.createReadStream(full).pipe(res);
    return;
  }
  const start = range[1] ? Number(range[1]) : Math.max(0, size - Number(range[2]));
  const end = range[1] && range[2] ? Math.min(Number(range[2]), size - 1) : size - 1;
  if (start >= size || start > end) {
    res.writeHead(416, { "Content-Range": `bytes */${size}` });
    res.end();
    return;
  }
  res.writeHead(206, {
    "Content-Type": type,
    "Content-Length": end - start + 1,
    "Content-Range": `bytes ${start}-${end}/${size}`,
    "Accept-Ranges": "bytes",
    "Cache-Control": "no-store",
  });
  fs.createReadStream(full, { start, end }).pipe(res);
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
    send(res, 200, "application/json", JSON.stringify(listAll()));
    return;
  }
  if (url.pathname === "/shot") {
    const file = url.searchParams.get("file");
    // Only files from the listing are served.
    const known = Object.values(listAll()).flat().some((shot) => shot.file === file);
    if (known) {
      sendFile(req, res, filePath(file));
      return;
    }
  }
  send(res, 404, "text/plain", "not found");
});

server.listen(port, "127.0.0.1", () => {
  console.log(`Screenshot composer: http://localhost:${port}`);
});
