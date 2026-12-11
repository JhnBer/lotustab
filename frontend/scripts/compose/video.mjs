// Turns PNG frames posted by the page into an mp4 with the local ffmpeg.
import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const jobs = new Map();

function start(fps) {
  const id = randomUUID();
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "lotustab-compose-"));
  const out = path.join(dir, "video.mp4");
  const ffmpeg = spawn("ffmpeg", [
    "-loglevel", "error",
    "-f", "image2pipe", "-framerate", String(fps), "-c:v", "png", "-i", "-",
    // H.264 with yuv420p needs even dimensions.
    "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
    "-c:v", "libx264", "-crf", "18", "-pix_fmt", "yuv420p", "-movflags", "+faststart",
    out,
  ], { stdio: ["pipe", "ignore", "pipe"] });
  const job = { dir, out, ffmpeg, log: "" };
  job.done = new Promise((resolve) => {
    ffmpeg.on("error", (err) => {
      job.log = err.code === "ENOENT" ? "ffmpeg is not installed (brew install ffmpeg)" : err.message;
      resolve(false);
    });
    ffmpeg.on("close", (code) => resolve(code === 0));
  });
  ffmpeg.stderr.on("data", (chunk) => { job.log += chunk; });
  ffmpeg.stdin.on("error", () => {}); // reported through job.done
  jobs.set(id, job);
  return id;
}

async function readBody(req) {
  const chunks = [];
  for await (const chunk of req) {
    chunks.push(chunk);
  }
  return Buffer.concat(chunks);
}

function reply(res, status, body, type = "text/plain") {
  res.writeHead(status, { "Content-Type": type });
  res.end(body);
}

export async function handleVideo(req, res, url) {
  // A custom header forces a CORS preflight, so other sites cannot call this.
  if (req.method !== "POST" || !req.headers["x-compose"]) {
    reply(res, 403, "forbidden");
    return;
  }
  if (url.pathname === "/api/video/start") {
    const fps = Math.min(60, Math.max(1, Number(url.searchParams.get("fps")) || 30));
    reply(res, 200, start(fps));
    return;
  }
  const job = jobs.get(url.searchParams.get("job"));
  if (!job) {
    reply(res, 404, "unknown job");
    return;
  }
  if (url.pathname === "/api/video/frame") {
    const png = await readBody(req);
    const repeat = Math.max(1, Number(url.searchParams.get("repeat")) || 1);
    for (let i = 0; i < repeat; i += 1) {
      if (job.ffmpeg.exitCode !== null || !job.ffmpeg.stdin.writable) {
        reply(res, 500, job.log || "ffmpeg stopped");
        return;
      }
      if (!job.ffmpeg.stdin.write(png)) {
        await Promise.race([once(job.ffmpeg.stdin, "drain"), job.done]);
      }
    }
    reply(res, 200, "ok");
    return;
  }
  job.ffmpeg.stdin.end();
  const ok = await job.done;
  if (ok) {
    reply(res, 200, fs.readFileSync(job.out), "video/mp4");
  } else {
    reply(res, 500, job.log || "ffmpeg failed");
  }
  jobs.delete(url.searchParams.get("job"));
  fs.rmSync(job.dir, { recursive: true, force: true });
}
