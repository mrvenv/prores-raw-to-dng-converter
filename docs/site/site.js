// Landing page: the sensor chart and direct download links. The page works
// without this script; links then lead to the Releases page.

// The chart: patches like those on a colour chart, drawn as the sensor's
// RGGB mosaic left of the split and in full colour right of it.
const PATCHES = [
  ["#73523f", "#c49480", "#5f7a9c", "#59693f", "#8480ae", "#69bdab"],
  ["#d97e32", "#4b5ba4", "#c1545f", "#5c3c69", "#9fbb42", "#e2a230"],
  ["#31409a", "#4a9448", "#ae3338", "#e9c722", "#ba5494", "#1a85a3"],
  ["#f3f3f2", "#c8c8c8", "#a0a0a0", "#797979", "#545454", "#343434"],
].map((row) => row.map((hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16))));
const GAP = [29, 28, 32];
const GAP_SHARE = 0.07; // of a patch, on each side
const CELL = 11; // CSS pixels per sensor pixel
const INTRO_MS = 1400;

const canvas = document.getElementById("chart");
const split = document.getElementById("split");
const context = canvas.getContext("2d");

function colourAt(u, v) {
  const x = u * PATCHES[0].length;
  const y = v * PATCHES.length;
  const inGap = [x % 1, y % 1].some((f) => f < GAP_SHARE || f > 1 - GAP_SHARE);
  return inGap ? GAP : PATCHES[Math.floor(y)][Math.floor(x)];
}

function draw() {
  const { clientWidth: width, clientHeight: height } = canvas;
  const scale = window.devicePixelRatio || 1;
  canvas.width = width * scale;
  canvas.height = height * scale;
  context.scale(scale, scale);
  const edge = (split.value / 100) * width;

  for (let row = 0; row * CELL < height; row++) {
    for (let column = 0; column * CELL < edge; column++) {
      const u = Math.min((column + 0.5) * CELL / width, 0.9999);
      const v = Math.min((row + 0.5) * CELL / height, 0.9999);
      const channel = (column % 2) + (row % 2); // RGGB: 0 red, 1 green, 2 blue
      const value = colourAt(u, v)[channel];
      const cell = [0, 0, 0];
      cell[channel] = value;
      context.fillStyle = `rgb(${cell})`;
      context.fillRect(column * CELL, row * CELL, CELL - 1, CELL - 1);
    }
  }

  context.save();
  context.beginPath();
  context.rect(edge, 0, width - edge, height);
  context.clip();
  context.fillStyle = `rgb(${GAP})`;
  context.fillRect(0, 0, width, height);
  const patchWidth = width / PATCHES[0].length;
  const patchHeight = height / PATCHES.length;
  PATCHES.forEach((patches, y) => patches.forEach((patch, x) => {
    context.fillStyle = `rgb(${patch})`;
    context.fillRect((x + GAP_SHARE) * patchWidth, (y + GAP_SHARE) * patchHeight,
      patchWidth * (1 - 2 * GAP_SHARE), patchHeight * (1 - 2 * GAP_SHARE));
  }));
  context.restore();

  context.fillStyle = "#fff";
  context.fillRect(edge - 2, 0, 4, height);
  context.beginPath();
  context.arc(edge, height / 2, 16, 0, 2 * Math.PI);
  context.fill();
}

// One sweep on load shows that the split moves; touching it stops the sweep.
function intro() {
  let stopped = false;
  split.addEventListener("input", () => { stopped = true; }, { once: true });
  const start = performance.now();
  const step = (now) => {
    if (stopped) return;
    const t = Math.min((now - start) / INTRO_MS, 1);
    split.value = 100 - 50 * (1 - (1 - t) ** 3);
    draw();
    if (t < 1) requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}

split.step = "any";
split.addEventListener("input", draw);
new ResizeObserver(draw).observe(canvas);
draw();
if (!matchMedia("(prefers-reduced-motion: reduce)").matches) intro();

// Downloads: the visitor's system first, and links straight to the files of
// the newest release that has them, betas included: a beta may be built for
// some systems only.
const RELEASES = "https://api.github.com/repos/mrvenv/prores-raw-to-dng-converter/releases?per_page=30";
const links = [...document.querySelectorAll("[data-file]")];
const button = document.getElementById("get");

function visitorSystem() {
  const agent = navigator.userAgent;
  if (/Android|iPhone|iPad/.test(agent)) return null;
  if (/Windows/.test(agent)) return { name: "Windows", file: "windows" };
  if (/Macintosh/.test(agent)) return { name: "Mac", file: "macos" };
  if (/Linux/.test(agent)) return { name: "Linux", file: "linux" };
  return null;
}

const system = visitorSystem();
if (system) {
  button.textContent = `Download for ${system.name}`;
  const own = links.filter((link) => link.dataset.file.startsWith(system.file));
  // A browser does not say which processor a Mac has, so neither is marked.
  if (own.length === 1) own[0].parentElement.classList.add("yours");
}

fetch(RELEASES)
  .then((response) => (response.ok ? response.json() : Promise.reject(new Error(response.status))))
  .then((releases) => {
    const [release] = releases;
    if (!release) return;
    const assets = releases.flatMap((each) => each.assets); // newest first
    for (const link of links) {
      const asset = assets.find(({ name }) => name.endsWith(link.dataset.file));
      if (asset) link.href = asset.browser_download_url;
    }
    const beta = release.prerelease ? ", a beta" : "";
    document.getElementById("version").textContent = `The newest version is ${release.tag_name}${beta}. Pick your system to download it.`;
  })
  .catch(() => {}); // the links still lead to the Releases page
