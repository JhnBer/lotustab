// Animation mode: slides (screenshots or screen recordings), each wiped over by the next one,
// and an optional camera: crop keys on the timeline that pan and zoom between them.
// Shares globals (shots, crop, images, drawSplit, ...) with the script in index.html.
const ANIM_STORE = "lotustab.compose.animation";
const EASINGS = {
  "ease in-out": (t) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2),
  "ease out": (t) => 1 - (1 - t) ** 3,
  "ease in": (t) => t ** 3,
  linear: (t) => t,
};
/** Camera keys also allow "hold": stay, then jump at the next key. */
const CAMERA_EASINGS = { ...EASINGS, hold: (t) => (t < 1 ? 0 : 1) };

const anim = {
  slides: [],
  loop: true,
  fps: 30,
  camera: [], // [{ t, x, y, w, h, easing }] in screenshot pixels, sorted by t
  ...JSON.parse(localStorage.getItem(ANIM_STORE) || "null"),
};
anim.camera ??= [];

const media = new Map(); // key -> { el, kind, file }
const layers = [document.createElement("canvas"), document.createElement("canvas")];
const fullFrame = document.createElement("canvas");
let time = 0;
let playing = 0;
let laneDrag = null;
/** While exporting, the preview must not touch the videos: it would seek them back to the playhead. */
let exporting = false;

function animating() {
  return $("mode").value === "animation";
}

// ---- Slides and their pictures or videos

const slideKind = (slide) => (isVideoFolder(slide.folder) ? "video" : "image");

/** Side A, and side B when the slide is split diagonally between two languages or themes. */
function sides(slide) {
  const a = { locale: slide.locale, theme: slide.theme };
  return slide.split ? [a, slide.split] : [a];
}

function shotFor(folder, side) {
  return shots[folder]?.find((s) => s.locale === side.locale && s.theme === side.theme);
}

// Videos get one element per slide and side: two slides may show the same file at different times.
function mediaKey(slide, i, s, file) {
  return slideKind(slide) === "video" ? `${i}:${s}:${file}` : `img:${file}`;
}

function slideMedia(i) {
  const slide = anim.slides[i];
  return sides(slide).map((side, s) => media.get(mediaKey(slide, i, s, shotFor(slide.folder, side)?.file)));
}

function newSlide(from = {}) {
  return {
    folder: $("folder").value,
    locale: $("localeA").value,
    theme: $("themeA").value,
    split: null,
    start: 0,
    end: null,
    hold: 1.2,
    move: 0.8,
    easing: "ease in-out",
    direction: "from left",
    ...from,
  };
}

async function loadSlides() {
  const wanted = new Map();
  anim.slides.forEach((slide, i) => {
    sides(slide).forEach((side, s) => {
      const shot = shotFor(slide.folder, side);
      if (!shot) throw new Error(`Slide ${i + 1}: no ${side.locale} ${side.theme} in ${slide.folder}`);
      wanted.set(mediaKey(slide, i, s, shot.file), shot);
    });
  });
  for (const [key, item] of media) {
    if (!wanted.has(key)) {
      if (item.kind === "video") item.el.removeAttribute("src");
      media.delete(key);
    }
  }
  await Promise.all([...wanted].filter(([key]) => !media.has(key)).map(async ([key, shot]) => {
    const src = "/shot?file=" + encodeURIComponent(shot.file);
    if (shot.kind === "video") {
      const el = Object.assign(document.createElement("video"), { muted: true, playsInline: true, preload: "auto", src });
      await new Promise((resolve, reject) => {
        el.addEventListener("loadeddata", resolve, { once: true });
        el.addEventListener("error", () => reject(new Error(`Cannot load ${shot.file}`)), { once: true });
      });
      // A paused video shows its new frame only once the seek is done.
      el.addEventListener("seeked", () => { if (!playing && !exporting && animating()) render(); });
      media.set(key, { el, kind: "video", file: shot.file });
    } else {
      const el = new Image();
      el.src = src;
      await el.decode();
      media.set(key, { el, kind: "image", file: shot.file });
    }
  }));
}

const slidesReady = () => anim.slides.length > 0 && anim.slides.every((_, i) => slideMedia(i).every(Boolean));

// ---- Time

/** Seconds of video a slide plays; 0 for a picture. */
function clipLength(i) {
  const slide = anim.slides[i];
  if (slideKind(slide) !== "video") return 0;
  const length = slideMedia(i)[0]?.el.duration || 0;
  const end = slide.end == null ? length : Math.min(slide.end, length);
  return Math.max(0, end - slide.start);
}

/** A picture holds; a video plays, then holds its last frame. */
const slideLength = (i) => clipLength(i) + anim.slides[i].hold;

// Hold and wipe segments in playback order.
function timeline() {
  const parts = [];
  let at = 0;
  anim.slides.forEach((slide, i) => {
    parts.push({ from: i, length: slideLength(i), at });
    at += slideLength(i);
    const next = i + 1 < anim.slides.length ? i + 1 : (anim.loop && i > 0 ? 0 : null);
    if (next !== null) {
      parts.push({ from: i, to: next, length: slide.move, at });
      at += slide.move;
    }
  });
  return parts.filter((part) => part.length > 0);
}

const duration = () => timeline().reduce((sum, part) => sum + part.length, 0);

function frameAt(t) {
  const parts = timeline();
  let left = t;
  for (const part of parts) {
    if (left < part.length) return { ...part, local: left, progress: left / part.length };
    left -= part.length;
  }
  const last = parts[parts.length - 1];
  return { ...last, local: last.length, progress: 1 };
}

/** Slides on screen in a frame and how far into each one we are. */
function visibleSlides(frame) {
  if (frame.to === undefined) return [{ i: frame.from, local: frame.local, live: true }];
  return [
    { i: frame.from, local: slideLength(frame.from), live: false },
    { i: frame.to, local: 0, live: false },
  ];
}

const videoTime = (i, local) => anim.slides[i].start + Math.min(local, clipLength(i));

/**
 * Puts every video at its time in the frame. Preview plays the live slide and corrects drift;
 * export (exact) seeks each frame and waits for it.
 */
async function syncMedia(frame, exact) {
  const used = new Set();
  const waits = [];
  for (const { i, local, live } of visibleSlides(frame)) {
    for (const item of slideMedia(i)) {
      if (item.kind !== "video") continue;
      used.add(item);
      const el = item.el;
      const want = Math.min(videoTime(i, local), Math.max(0, el.duration - 0.001));
      const run = !exact && playing && live && local < clipLength(i);
      if (run) {
        if (el.paused) el.play().catch(() => {});
        if (Math.abs(el.currentTime - want) > 0.3) el.currentTime = want;
        continue;
      }
      if (!el.paused) el.pause();
      if (Math.abs(el.currentTime - want) > (exact ? 0.0005 : 0.02)) {
        if (exact) waits.push(new Promise((resolve) => el.addEventListener("seeked", resolve, { once: true })));
        el.currentTime = want;
      }
    }
  }
  for (const item of media.values()) {
    if (item.kind === "video" && !used.has(item) && !item.el.paused) item.el.pause();
  }
  await Promise.all(waits);
}

// ---- Drawing

function fit(canvas, w, h) {
  if (canvas.width !== w || canvas.height !== h) Object.assign(canvas, { width: w, height: h });
}

const fullRect = () => ({ x: 0, y: 0, w: source.width, h: source.height });

/** One slide at full size, split between its two sides when it has a B side. */
function paintSlide(layer, i) {
  fit(layer, source.width, source.height);
  const els = slideMedia(i).map((item) => item.el);
  const full = fullRect();
  const ctx = layer.getContext("2d");
  if (els.length === 1) {
    drawSplit(ctx, full, full, [els[0], els[0]], 0, 0);
  } else {
    drawSplit(ctx, full, full, els, Number(anim.slides[i].split.position) || 0, Number($("line").value));
  }
  return layer;
}

/** The whole frame at screenshot size; the camera crops it afterwards. */
function composeFrame(frame) {
  fit(fullFrame, source.width, source.height);
  const ctx = fullFrame.getContext("2d");
  const full = fullRect();
  const current = paintSlide(layers[0], frame.from);
  if (frame.to === undefined) {
    ctx.drawImage(current, 0, 0);
    return fullFrame;
  }
  const slide = anim.slides[frame.from];
  const eased = EASINGS[slide.easing](frame.progress);
  const next = paintSlide(layers[1], frame.to);
  // Position -1..1 sweeps the line across the whole picture.
  const fromLeft = slide.direction === "from left";
  const pair = fromLeft ? [next, current] : [current, next];
  const position = fromLeft ? eased * 2 - 1 : 1 - eased * 2;
  const line = eased > 0.001 && eased < 0.999 ? Number($("line").value) : 0;
  drawSplit(ctx, full, full, pair, position, line);
  return fullFrame;
}

// ---- Camera

function cameraAt(t) {
  const keys = anim.camera;
  if (!keys.length) return null;
  if (t <= keys[0].t) return { ...keys[0] };
  const last = keys[keys.length - 1];
  if (t >= last.t) return { ...last };
  const k = keys.findIndex((key, i) => key.t <= t && t < keys[i + 1].t);
  const a = keys[k];
  const b = keys[k + 1];
  const e = (CAMERA_EASINGS[a.easing] ?? EASINGS["ease in-out"])((t - a.t) / (b.t - a.t));
  // Zoom changes by a constant factor per step, so zooming in and out feel the same speed.
  const w = a.w * (b.w / a.w) ** e;
  const h = w * (a.h / a.w);
  const cx = a.x + a.w / 2 + (b.x + b.w / 2 - a.x - a.w / 2) * e;
  const cy = a.y + a.h / 2 + (b.y + b.h / 2 - a.y - a.h / 2) * e;
  return { x: cx - w / 2, y: cy - h / 2, w, h };
}

const viewAt = (t) => cameraAt(t) ?? crop;

/** Index of the key at time t, if one is within half a frame. */
const keyAt = (t) => anim.camera.findIndex((key) => Math.abs(key.t - t) < 0.5 / anim.fps);

/** The key that starts the segment the playhead is in. */
function segmentKey(t) {
  let found = -1;
  anim.camera.forEach((key, i) => { if (key.t <= t + 0.5 / anim.fps) found = i; });
  return found;
}

function upsertKey(t, rect) {
  const at = keyAt(t);
  const value = { x: rect.x, y: rect.y, w: rect.w, h: rect.h };
  if (at >= 0) {
    Object.assign(anim.camera[at], value);
  } else {
    anim.camera.push({ t, ...value, easing: "ease in-out" });
    anim.camera.sort((a, b) => a.t - b.t);
  }
  saveAnim();
}

/** Called by the crop editor while dragging: with a camera, the edit becomes a key at the playhead. */
function cropEdited() {
  if (anim.camera.length) upsertKey(time, crop);
}

/** The crop ratio changed: keep each key's center and width, fit the height. */
function ratioChanged() {
  const r = ratio();
  if (!r) return;
  for (const key of anim.camera) {
    const cx = key.x + key.w / 2;
    const cy = key.y + key.h / 2;
    const w = Math.min(key.w, source.width, source.height * r);
    const h = w / r;
    key.w = w;
    key.h = h;
    key.x = clamp(cx - w / 2, 0, source.width - w);
    key.y = clamp(cy - h / 2, 0, source.height - h);
  }
  saveAnim();
}

/** Output size stays fixed while the camera moves: from the first key, or the static crop. */
function sizeResult() {
  const base = anim.camera[0] ?? crop;
  const width = Math.min(4000, Number($("width").value) || Math.round(base.w));
  fit(result, Math.max(1, width), Math.max(1, Math.round(width * base.h / base.w)));
}

// ---- Preview

function drawAnimation() {
  saveState();
  if (!slidesReady() || !images || exporting) return;
  const total = duration();
  time = Math.min(time, total);
  const frame = frameAt(time);
  // While the crop is dragged, the editor owns it; otherwise the camera does.
  if (!drag) {
    const camera = cameraAt(time);
    if (camera) crop = camera;
  }
  sizeResult();
  syncMedia(frame, false);
  const full = composeFrame(frame);
  result.getContext("2d").drawImage(full, crop.x, crop.y, crop.w, crop.h, 0, 0, result.width, result.height);

  // Source: the whole frame, dimmed outside the crop.
  const ctx = source.getContext("2d");
  ctx.drawImage(full, 0, 0);
  ctx.fillStyle = "rgba(0,0,0,.65)";
  ctx.fillRect(0, 0, source.width, source.height);
  ctx.drawImage(full, crop.x, crop.y, crop.w, crop.h, crop.x, crop.y, crop.w, crop.h);
  const px = source.width / source.clientWidth || 1;
  ctx.strokeStyle = anim.camera.length ? "#60a5fa" : "#f472b6";
  ctx.lineWidth = 2 * px;
  ctx.strokeRect(crop.x, crop.y, crop.w, crop.h);
  ctx.fillStyle = ctx.strokeStyle;
  for (const [x, y] of corners()) ctx.fillRect(x - 5 * px, y - 5 * px, 10 * px, 10 * px);

  $("scrub").max = total;
  $("scrub").value = time;
  $("size").textContent = `Result ${result.width} × ${result.height}, ${time.toFixed(2)} / ${total.toFixed(2)} s`;
  updateCameraBar();
  drawLane();
}

function updateCameraBar() {
  const at = keyAt(time);
  const seg = segmentKey(time);
  $("keyDelete").disabled = at < 0;
  $("keyEasing").disabled = seg < 0 || seg === anim.camera.length - 1;
  if (seg >= 0) $("keyEasing").value = anim.camera[seg].easing;
  $("keyAdd").textContent = at >= 0 ? "Update key" : "+ Camera key";
  const zoom = source.width / crop.w;
  $("cameraInfo").textContent = anim.camera.length
    ? `${anim.camera.length} key${anim.camera.length > 1 ? "s" : ""} · zoom ${zoom.toFixed(2)}×${at >= 0 ? " · on key" : ""}`
    : "No camera: the crop stays still. Add a key to animate it.";
}

// ---- Timeline lane: slides, zoom curve, camera keys

const LANE = { top: 26, bottom: 80 };

function laneX(t, width, total) {
  return 6 + (width - 12) * (total > 0 ? t / total : 0);
}

function drawLane() {
  const lane = $("lane");
  const dpr = devicePixelRatio || 1;
  fit(lane, Math.round(lane.clientWidth * dpr), Math.round(84 * dpr));
  const ctx = lane.getContext("2d");
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  const width = lane.clientWidth;
  const total = duration();
  ctx.fillStyle = "#161616";
  ctx.fillRect(0, 0, width, 84);
  ctx.font = "11px system-ui, sans-serif";
  ctx.textBaseline = "middle";

  for (const part of timeline()) {
    const x0 = laneX(part.at, width, total);
    const x1 = laneX(part.at + part.length, width, total);
    if (part.to === undefined) {
      const slide = anim.slides[part.from];
      ctx.fillStyle = part.from % 2 ? "#2b2b2b" : "#333";
      ctx.fillRect(x0, 2, x1 - x0, 20);
      ctx.save();
      ctx.beginPath();
      ctx.rect(x0, 2, x1 - x0, 20);
      ctx.clip();
      ctx.fillStyle = "#ccc";
      const kind = slideKind(slide) === "video" ? "▶ " : "";
      const split = slide.split ? ` | ${slide.split.locale} ${slide.split.theme}` : "";
      ctx.fillText(`${part.from + 1} ${kind}${slide.locale} ${slide.theme}${split}`, x0 + 5, 12);
      ctx.restore();
    } else {
      ctx.fillStyle = "rgba(244,114,182,.35)";
      ctx.fillRect(x0, 2, x1 - x0, 20);
    }
  }

  // Zoom curve: 1× at the bottom.
  const samples = 240;
  const zooms = [];
  for (let s = 0; s <= samples; s += 1) zooms.push(source.width / viewAt((total * s) / samples).w);
  const maxZoom = Math.max(2, ...zooms);
  const zoomY = (z) => LANE.bottom - ((z - 1) / (maxZoom - 1)) * (LANE.bottom - LANE.top - 4);
  ctx.strokeStyle = "#333";
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(0, zoomY(1) + 0.5);
  ctx.lineTo(width, zoomY(1) + 0.5);
  ctx.stroke();
  ctx.strokeStyle = "#60a5fa";
  ctx.lineWidth = 1.5;
  ctx.beginPath();
  zooms.forEach((z, s) => {
    const x = laneX((total * s) / samples, width, total);
    if (s === 0) ctx.moveTo(x, zoomY(z));
    else ctx.lineTo(x, zoomY(z));
  });
  ctx.stroke();
  ctx.fillStyle = "#666";
  ctx.fillText(`zoom ${maxZoom.toFixed(1)}×`, 6, LANE.top + 6);

  const at = keyAt(time);
  anim.camera.forEach((key, i) => {
    const x = laneX(key.t, width, total);
    const y = zoomY(source.width / key.w);
    ctx.fillStyle = i === at ? "#f472b6" : "#eee";
    ctx.beginPath();
    ctx.moveTo(x, y - 6);
    ctx.lineTo(x + 6, y);
    ctx.lineTo(x, y + 6);
    ctx.lineTo(x - 6, y);
    ctx.closePath();
    ctx.fill();
  });

  const x = laneX(time, width, total);
  ctx.strokeStyle = "#fff";
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(x + 0.5, 0);
  ctx.lineTo(x + 0.5, 84);
  ctx.stroke();
}

function laneTime(e) {
  const box = $("lane").getBoundingClientRect();
  const total = duration();
  return clamp(((e.clientX - box.left - 6) / (box.width - 12)) * total, 0, total);
}

$("lane").addEventListener("pointerdown", (e) => {
  if (!slidesReady()) return;
  stop();
  $("lane").setPointerCapture(e.pointerId);
  const box = $("lane").getBoundingClientRect();
  const total = duration();
  const hit = anim.camera.find((key) => Math.abs(laneX(key.t, box.width, total) - (e.clientX - box.left)) < 7);
  laneDrag = hit ? { key: hit } : { seek: true };
  time = hit ? hit.t : laneTime(e);
  render();
});
$("lane").addEventListener("pointermove", (e) => {
  if (!laneDrag) return;
  time = laneTime(e);
  if (laneDrag.key) laneDrag.key.t = time;
  render();
});
$("lane").addEventListener("pointerup", () => {
  if (laneDrag?.key) {
    anim.camera.sort((a, b) => a.t - b.t);
    saveAnim();
  }
  laneDrag = null;
});
addEventListener("resize", () => { if (animating() && slidesReady()) drawLane(); });

// ---- Playback

function stop() {
  cancelAnimationFrame(playing);
  playing = 0;
  $("play").textContent = "Play";
  for (const item of media.values()) if (item.kind === "video") item.el.pause();
}

function play() {
  if (playing) return stop();
  $("play").textContent = "Pause";
  if (time >= duration()) time = 0;
  let last = performance.now();
  const tick = (now) => {
    time += (now - last) / 1000;
    last = now;
    if (time >= duration()) {
      time = anim.loop ? time % duration() : duration();
      if (!anim.loop) stop();
    }
    render();
    if (playing) playing = requestAnimationFrame(tick);
  };
  playing = requestAnimationFrame(tick);
}

function saveAnim() {
  localStorage.setItem(ANIM_STORE, JSON.stringify(anim));
}

/** The first slide sets the picture size the crop and camera are measured in. */
function useFirstSlideAsSource() {
  const first = slideMedia(0)[0];
  if (!animating() || !first) return;
  images = [first.el, first.el];
  const w = mediaWidth(first.el);
  const h = mediaHeight(first.el);
  if (source.width !== w || source.height !== h) {
    source.width = w;
    source.height = h;
    resetCrop();
  }
}

async function changed() {
  saveAnim();
  try {
    await loadSlides();
    useFirstSlideAsSource();
    $("status").textContent = "";
    render();
  } catch (err) {
    stop();
    $("status").textContent = err.message;
  }
}

// ---- Slide rows

/** A select or number input bound to obj[key]. */
function control(obj, key, label, values, opts = {}) {
  const wrap = document.createElement("label");
  wrap.textContent = label;
  const input = document.createElement(values ? "select" : "input");
  if (values) {
    setOptions(input, values, obj[key]);
    // A value the folder lacks would stay in the slide while the select shows another.
    if (values.length && !values.includes(obj[key])) obj[key] = input.value;
  } else {
    Object.assign(input, { type: "number", min: opts.min ?? 0, max: opts.max ?? 600, step: opts.step ?? 0.1 });
    input.value = obj[key] ?? "";
    if (opts.placeholder) input.placeholder = opts.placeholder;
  }
  input.addEventListener("change", () => {
    if (values) {
      obj[key] = input.value;
    } else if (opts.nullable && input.value === "") {
      obj[key] = null;
    } else {
      obj[key] = clamp(Number(input.value) || 0, opts.min ?? 0, opts.max ?? 600);
    }
    opts.after?.();
    changed();
  });
  wrap.append(input);
  return wrap;
}

function checkbox(label, checked, onChange) {
  const wrap = document.createElement("label");
  wrap.textContent = label;
  const input = Object.assign(document.createElement("input"), { type: "checkbox", checked });
  input.addEventListener("change", () => onChange(input.checked));
  wrap.append(input);
  return wrap;
}

function button(text, title, onClick, disabled = false) {
  const el = Object.assign(document.createElement("button"), { textContent: text, title, disabled });
  el.addEventListener("click", onClick);
  return el;
}

function edit(change) {
  change(anim.slides);
  renderSlides();
  changed();
}

function renderSlides() {
  $("slides").replaceChildren(...anim.slides.map((slide, i) => {
    slide.split ??= null;
    slide.start ??= 0;
    slide.end ??= null;
    const row = document.createElement("div");
    row.className = "slide";
    const locales = [...new Set((shots[slide.folder] ?? []).map((s) => s.locale))].sort();
    const video = slideKind(slide) === "video";
    const resetClip = () => {
      slide.start = 0;
      slide.end = null;
      renderSlides();
    };
    const first = slideMedia(i)[0];
    const length = first?.kind === "video" ? first.el.duration : null;
    row.append(
      Object.assign(document.createElement("b"), { textContent: i + 1 }),
      Object.assign(document.createElement("span"), { className: "kind", textContent: video ? "video" : "picture" }),
      control(slide, "folder", "Folder", Object.keys(shots).sort(), { after: resetClip }),
      control(slide, "locale", "Language", locales),
      control(slide, "theme", "Theme", ["light", "dark"]),
      checkbox("Split", Boolean(slide.split), (on) => {
        slide.split = on
          ? {
            locale: locales.find((l) => l !== slide.locale) ?? slide.locale,
            theme: slide.theme === "light" ? "dark" : "light",
            position: 0,
          }
          : null;
        renderSlides();
        changed();
      }),
    );
    if (slide.split) {
      row.append(
        control(slide.split, "locale", "B language", locales),
        control(slide.split, "theme", "B theme", ["light", "dark"]),
        control(slide.split, "position", "Split at", null, { min: -1, max: 1, step: 0.05 }),
      );
    }
    row.append(Object.assign(document.createElement("span"), { className: "sep" }));
    if (video) {
      row.append(
        control(slide, "start", "Start, s", null, { max: length ?? 600 }),
        control(slide, "end", "End, s", null, { nullable: true, max: length ?? 600, placeholder: length ? length.toFixed(1) : "end" }),
        control(slide, "hold", "Then hold, s", null, { max: 30 }),
      );
    } else {
      row.append(control(slide, "hold", "Hold, s", null, { max: 30 }));
    }
    row.append(
      control(slide, "move", "Wipe, s", null, { max: 30 }),
      control(slide, "easing", "Easing", Object.keys(EASINGS)),
      control(slide, "direction", "Next comes", ["from left", "from right"]),
      button("↑", "Move up", () => edit((s) => s.splice(i - 1, 0, ...s.splice(i, 1))), i === 0),
      button("⧉", "Duplicate", () => edit((s) => s.splice(i + 1, 0, structuredClone(slide)))),
      button("✕", "Remove", () => edit((s) => s.splice(i, 1)), anim.slides.length === 1),
    );
    return row;
  }));
}

// ---- Export

/** Frames with the same key look the same, so one picture is sent and repeated. */
function frameKey(frame, view) {
  const shown = visibleSlides(frame)
    .map(({ i, local }) => `${i}@${clipLength(i) ? videoTime(i, local).toFixed(3) : "-"}`)
    .join(",");
  const wipe = frame.to === undefined ? "" : `w${frame.progress.toFixed(5)}`;
  return `${shown}|${wipe}|${view.x.toFixed(2)},${view.y.toFixed(2)},${view.w.toFixed(2)}`;
}

async function exportVideo() {
  stop();
  const post = async (url, body) => {
    const res = await fetch(url, { method: "POST", headers: { "X-Compose": "1" }, body });
    if (!res.ok) throw new Error(await res.text());
    return res;
  };
  $("export").disabled = true;
  exporting = true;
  try {
    await loadSlides();
    const fps = anim.fps;
    const total = Math.max(1, Math.round(duration() * fps));
    sizeResult();
    const canvas = Object.assign(document.createElement("canvas"), { width: result.width, height: result.height });
    const ctx = canvas.getContext("2d");
    const job = await (await post(`/api/video/start?fps=${fps}`)).text();
    let pending = null;
    let repeat = 0;
    let lastKey = null;
    const send = async () => {
      if (pending) await post(`/api/video/frame?job=${job}&repeat=${repeat}`, pending);
    };
    for (let i = 0; i < total; i += 1) {
      const t = i / fps;
      const frame = frameAt(t);
      const view = viewAt(t);
      const key = frameKey(frame, view);
      if (key === lastKey) {
        repeat += 1;
        continue;
      }
      await send();
      await syncMedia(frame, true);
      ctx.drawImage(composeFrame(frame), view.x, view.y, view.w, view.h, 0, 0, canvas.width, canvas.height);
      pending = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
      repeat = 1;
      lastKey = key;
      $("status").textContent = `Rendering ${Math.round((i / total) * 100)}%`;
    }
    await send();
    const video = await (await post(`/api/video/finish?job=${job}`)).blob();
    const a = document.createElement("a");
    a.href = URL.createObjectURL(video);
    a.download = "lotustab.mp4";
    a.click();
    URL.revokeObjectURL(a.href);
    $("status").textContent = "Video saved";
  } catch (err) {
    $("status").textContent = err.message;
  } finally {
    exporting = false;
    $("export").disabled = false;
    render();
  }
}

function setMode() {
  stop();
  document.body.classList.toggle("animation", animating());
  if (animating()) {
    if (!anim.slides.length) {
      anim.slides = [
        newSlide(),
        newSlide({ locale: $("localeB").value, theme: $("themeB").value }),
      ];
    }
    renderSlides();
    changed();
  } else {
    reload();
  }
}

// ---- Wiring

$("mode").addEventListener("change", setMode);
$("play").addEventListener("click", play);
$("scrub").addEventListener("input", () => {
  stop();
  time = Number($("scrub").value);
  render();
});
$("addSlide").addEventListener("click", () => edit((s) => s.push(newSlide(structuredClone(s[s.length - 1])))));
$("loop").checked = anim.loop;
$("loop").addEventListener("change", () => { anim.loop = $("loop").checked; changed(); });
$("fps").value = anim.fps;
$("fps").addEventListener("change", () => { anim.fps = Number($("fps").value); changed(); });
$("export").addEventListener("click", exportVideo);

setOptions($("keyEasing"), Object.keys(CAMERA_EASINGS), "ease in-out");
$("keyAdd").addEventListener("click", () => { stop(); upsertKey(time, crop); render(); });
$("keyDelete").addEventListener("click", () => {
  const at = keyAt(time);
  if (at >= 0) anim.camera.splice(at, 1);
  saveAnim();
  render();
});
$("keyClear").addEventListener("click", () => {
  if (anim.camera.length && !confirm("Remove every camera key?")) return;
  anim.camera = [];
  saveAnim();
  render();
});
$("keyEasing").addEventListener("change", () => {
  const seg = segmentKey(time);
  if (seg >= 0) anim.camera[seg].easing = $("keyEasing").value;
  saveAnim();
  render();
});
function jumpKey(dir) {
  stop();
  const eps = 0.5 / anim.fps;
  const keys = dir < 0 ? [...anim.camera].reverse() : anim.camera;
  const next = keys.find((key) => (dir < 0 ? key.t < time - eps : key.t > time + eps));
  if (next) time = next.t;
  render();
}
$("keyPrev").addEventListener("click", () => jumpKey(-1));
$("keyNext").addEventListener("click", () => jumpKey(1));

// Space plays, K adds a key, ←/→ step one frame (not while typing in a field).
addEventListener("keydown", (e) => {
  if (!animating() || e.target.closest?.("input, select, textarea")) return;
  if (e.key === " ") {
    e.preventDefault();
    play();
  } else if (e.key === "k" || e.key === "K") {
    upsertKey(time, crop);
    render();
  } else if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
    e.preventDefault();
    stop();
    time = clamp(time + (e.key === "ArrowLeft" ? -1 : 1) / anim.fps, 0, duration());
    render();
  }
});

init().then(() => { if (images) setMode(); });
