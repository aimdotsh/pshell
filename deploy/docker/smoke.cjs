// Run from the repository root. Each run owns its own Compose project and volume.
const { chromium } = require("playwright-core");
const { execFileSync } = require("node:child_process");
const { randomBytes } = require("node:crypto");
const assert = require("node:assert/strict");

const project = "pshelltest" + randomBytes(8).toString("hex");
const password = randomBytes(24).toString("hex");
function compose(...args) {
  return execFileSync("docker", ["compose", "-f", "compose.yaml", "-p", project, ...args], {
    encoding: "utf8", stdio: ["ignore", args[0] === "build" ? "inherit" : "pipe", "inherit"],
    env: { ...process.env, PSHELL_PASSWORD: password, PSHELL_PORT: "0" },
  })?.trim();
}
async function test() {
  compose("build");
  assert.throws(() => compose("run", "--rm", "-e", "PSHELL_PASSWORD=short", "pshell"));
  compose("up", "-d", "--wait", "--wait-timeout", "90");
  const addr = compose("port", "pshell", "8090");
  assert.match(addr, /^127\.0\.0\.1:\d+$/);
  const url = "http://" + addr;
  assert.equal((await fetch(url)).status, 401);
  assert.equal((await fetch(url + "/websockify", {headers: {Origin: url}})).status, 401);
  const auth = "Basic " + Buffer.from("pshell:" + password).toString("base64");
  assert.equal((await fetch(url + "/websockify", {
    headers: {Origin: "https://invalid.example", Authorization: auth},
  })).status, 403);
  const browser = await chromium.launch({executablePath: process.env.CHROME_PATH});
  try {
    const page = await browser.newPage({httpCredentials: {username: "pshell", password, origin: url}});
    page.on("pageerror", error => console.error(error.message));
    page.on("response", r => { if (r.status() >= 400) console.error(r.status(), r.url()); });
    await page.goto(url);
    await page.waitForSelector("html.noVNC_connected canvas", {timeout: 60000});
    await page.waitForFunction(() => {
      const c = document.querySelector("canvas");
      if (!c || c.width < 640) return false;
      const pixels = c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
      for (let i = 0; i < pixels.length; i += 256) if (pixels[i] !== pixels[0]) return true;
      return false;
    });
    console.log("Authenticated browser received desktop pixels");
  } finally {
    await browser.close();
  }
  const inside = (...args) => compose("exec", "-T", "pshell", ...args);
  assert.equal(inside("id", "-u"), "10001");
  assert.match(inside("xwininfo", "-root", "-tree"), /"pshell"/i);
  if (process.env.SAVE_TESTED_IMAGE === "true") {
    // Export the tested image, never the running container or its volume.
    const id = execFileSync("docker", ["inspect", "-f", "{{.Image}}", compose("ps", "-q", "pshell")], {
      encoding: "utf8",
    }).trim();
    execFileSync("docker", ["tag", id, "pshell:tested"]);
  }
  inside("touch", "/data/volume-check");
  compose("up", "-d", "--force-recreate", "--wait", "--wait-timeout", "90");
  inside("test", "-f", "/data/volume-check");
  console.log("Volume survived container recreation");
}
test().catch(err => {
  console.error(err.message);
  console.error(compose("logs", "--tail", "50"));
  process.exitCode = 1;
}).finally(() => compose("down", "-v"));
