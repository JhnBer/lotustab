// Animation mode: a list of slides, each wiped over by the next one.
// Shares globals (shots, crop, drawSplit, ...) with the script in index.html.
const ANIM_STORE = "lotustab.compose.animation";
const EASINGS = {
  "ease in-out": (t) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2),
  "ease out": (t) => 1 - (1 - t) ** 3,
  "ease in": (t) => t ** 3,
  linear: (t) => t,
};

const anim = JSON.parse(localStorage.getItem(ANIM_STORE) || "null") || { slides: [], loop: true, fps: 30 };
const slideImages = new Map(); // file -> decoded image
let time = 0;
let playing = 0;

function slideFile(slide) {
  return shots[slide.folder]?.find((s) => s.locale === slide.locale && s.theme === slide.theme)?.file;
}

function newSlide(from = {}) {
  return {
    folder: $("folder").value,
    locale: $("localeA").value,
    theme: $("themeA").value,
    hold: 1.2,
    move: 0.8,
    easing: "ease in-out",
    direction: "from left",
    ...from,
  };
}

async function loadSlides() {
  const files = anim.slides.map(slideFile);
  const missing = files.findIndex((file) => !file);
  if (missing >= 0) throw new Error(`Slide ${missing + 1}: no screenshot for this language and theme`);
  await Promise.all(files.filter((file) => !slideImages.has(file)).map(async (file) => {
    const img = new Image();
    img.src = "/shot?file=" + encodeURIComponent(file);
    await img.decode();
    slideImages.set(file, img);
  }));
}

// Hold and wipe segments in playback order.
function timeline() {
  const parts = [];
  anim.slides.forEach((slide, i) => {
    parts.push({ from: i, length: slide.hold });
    const next = i + 1 < anim.slides.length ? i + 1 : (anim.loop && i > 0 ? 0 : null);
    if (next !== null) parts.push({ from: i, to: next, length: slide.move });
  });
  return parts.filter((part) => part.length > 0);
}

const duration = () => timeline().reduce((sum, part) => sum + part.length, 0);

function frameAt(t) {
  let left = t;
  const parts = timeline();
  for (const part of parts) {
    if (left < part.length) return { ...part, progress: left / part.length };
    left -= part.length;
  }
  return { ...parts[parts.length - 1], progress: 1 };
}

function drawFrame(ctx, frame) {
  const dest = { x: 0, y: 0, w: ctx.canvas.width, h: ctx.canvas.height };
  const image = (i) => slideImages.get(slideFile(anim.slides[i]));
  const current = image(frame.from);
  if (!current) return;
  if (frame.to === undefined) {
    drawSplit(ctx, crop, dest, [current, current], 0, 0);
    return;
  }
  const slide = anim.slides[frame.from];
  const eased = EASINGS[slide.easing](frame.progress);
  const next = image(frame.to);
  if (!next) return;
  // Position -1..1 sweeps the line across the whole crop.
  const fromLeft = slide.direction === "from left";
  const pair = fromLeft ? [next, current] : [current, next];
  const position = fromLeft ? eased * 2 - 1 : 1 - eased * 2;
  const line = eased > 0.001 && eased < 0.999 ? Number($("line").value) : 0;
  drawSplit(ctx, crop, dest, pair, position, line);
}

function animating() {
  return $("mode").value === "animation";
}

function drawPreview() {
  if (!anim.slides.length) return;
  const total = duration();
  time = Math.min(time, total);
  drawFrame(result.getContext("2d"), frameAt(time));
  $("scrub").max = total;
  $("scrub").value = time;
  $("size").textContent = `Result ${result.width} × ${result.height}, ${time.toFixed(1)} / ${total.toFixed(1)} s`;
}

function stop() {
  cancelAnimationFrame(playing);
  playing = 0;
  $("play").textContent = "Play";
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
    drawPreview();
    if (playing) playing = requestAnimationFrame(tick);
  };
  playing = requestAnimationFrame(tick);
}

async function changed() {
  localStorage.setItem(ANIM_STORE, JSON.stringify(anim));
  try {
    await loadSlides();
    $("status").textContent = "";
    render();
  } catch (err) {
    stop();
    $("status").textContent = err.message;
  }
}

function control(slide, key, label, values) {
  const wrap = document.createElement("label");
  wrap.textContent = label;
  const input = document.createElement(values ? "select" : "input");
  if (values) {
    setOptions(input, values, slide[key]);
  } else {
    Object.assign(input, { type: "number", min: 0, max: 30, step: 0.1, value: slide[key] });
  }
  input.addEventListener("change", () => {
    slide[key] = values ? input.value : Math.max(0, Number(input.value) || 0);
    if (key === "folder") renderSlides();
    changed();
  });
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
    const row = document.createElement("div");
    row.className = "slide";
    const locales = [...new Set((shots[slide.folder] ?? []).map((s) => s.locale))].sort();
    row.append(
      Object.assign(document.createElement("b"), { textContent: i + 1 }),
      control(slide, "folder", "Folder", Object.keys(shots).sort()),
      control(slide, "locale", "Language", locales),
      control(slide, "theme", "Theme", ["light", "dark"]),
      control(slide, "hold", "Hold, s"),
      control(slide, "move", "Wipe, s"),
      control(slide, "easing", "Easing", Object.keys(EASINGS)),
      control(slide, "direction", "Next comes", ["from left", "from right"]),
      button("↑", "Move up", () => edit((s) => s.splice(i - 1, 0, ...s.splice(i, 1))), i === 0),
      button("⧉", "Duplicate", () => edit((s) => s.splice(i + 1, 0, { ...slide }))),
      button("✕", "Remove", () => edit((s) => s.splice(i, 1)), anim.slides.length === 1),
    );
    return row;
  }));
}

async function exportVideo() {
  stop();
  const post = async (url, body) => {
    const res = await fetch(url, { method: "POST", headers: { "X-Compose": "1" }, body });
    if (!res.ok) throw new Error(await res.text());
    return res;
  };
  $("export").disabled = true;
  try {
    await loadSlides();
    const fps = anim.fps;
    const total = Math.max(1, Math.round(duration() * fps));
    const canvas = Object.assign(document.createElement("canvas"), { width: result.width, height: result.height });
    const ctx = canvas.getContext("2d");
    const job = await (await post(`/api/video/start?fps=${fps}`)).text();
    for (let i = 0; i < total;) {
      const frame = frameAt(i / fps);
      // Still frames are identical, so send one and let the server repeat it.
      let repeat = 1;
      while (frame.to === undefined && i + repeat < total) {
        const other = frameAt((i + repeat) / fps);
        if (other.to !== undefined || other.from !== frame.from) break;
        repeat += 1;
      }
      drawFrame(ctx, frame);
      const png = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
      await post(`/api/video/frame?job=${job}&repeat=${repeat}`, png);
      i += repeat;
      $("status").textContent = `Rendering ${Math.round((i / total) * 100)}%`;
    }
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
    $("export").disabled = false;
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
    render();
  }
}

$("mode").addEventListener("change", setMode);
$("play").addEventListener("click", play);
$("scrub").addEventListener("input", () => {
  stop();
  time = Number($("scrub").value);
  drawPreview();
});
$("addSlide").addEventListener("click", () => edit((s) => s.push(newSlide(s[s.length - 1]))));
$("loop").checked = anim.loop;
$("loop").addEventListener("change", () => { anim.loop = $("loop").checked; changed(); });
$("fps").value = anim.fps;
$("fps").addEventListener("change", () => { anim.fps = Number($("fps").value); changed(); });
$("export").addEventListener("click", exportVideo);

init().then(() => { if (images) setMode(); });
