// Landing page: direct download links. The page works without this script;
// the links then lead to the Releases page.

// Downloads: the visitor's system first, and links straight to the files of
// the newest release, betas included.
const RELEASES = "https://api.github.com/repos/mrvenv/prores-raw-to-dng-converter/releases?per_page=1";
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
  .then(([release]) => {
    if (!release) return;
    for (const link of links) {
      const asset = release.assets.find(({ name }) => name.endsWith(link.dataset.file));
      if (asset) link.href = asset.browser_download_url;
    }
    const beta = release.prerelease ? ", a beta" : "";
    document.getElementById("version").textContent = `The newest version is ${release.tag_name}${beta}. Pick your system to download it.`;
  })
  .catch(() => {}); // the links still lead to the Releases page
