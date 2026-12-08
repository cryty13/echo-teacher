// Records the frames of docs/demo.gif: drives the built page in headless Chrome against
// a scripted server (e2e/demo-server.mjs). The answers are scripted, not from a
// model. Run with: npm run build && node e2e/demo.mjs <frames dir>
import fs from "node:fs";
import path from "node:path";
import puppeteer from "puppeteer-core";
import { ready, stop } from "./demo-server.mjs";
const out = process.argv[2] || "/tmp/demo-frames";
fs.mkdirSync(out, { recursive: true });
await ready;
const browser = await puppeteer.launch({ executablePath: process.env.CHROME || "/usr/bin/google-chrome", headless: "new",
  args: ["--no-sandbox", "--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--autoplay-policy=no-user-gesture-required"] });
const page = await browser.newPage();
await page.setViewport({ width: 900, height: 780, deviceScaleFactor: 1 });
await page.emulateMediaFeatures([{ name: "prefers-color-scheme", value: "dark" }]);
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const clickText = async (t) => { const h = await page.evaluateHandle((t) => [...document.querySelectorAll("button, summary, a")].filter((b) => b.textContent.includes(t)).pop(), t); await h.asElement().click(); };

await page.goto("http://localhost:8099/", { waitUntil: "networkidle0" });
let n = 0, recording = true;
const times = [];
const loop = (async () => {
  while (recording) {
    const file = path.join(out, `f${String(n++).padStart(4, "0")}.png`);
    await page.screenshot({ path: file });
    times.push(Date.now());
    await wait(60);
  }
})();

await wait(900);
await clickText("Começar");
await page.waitForFunction(() => !document.querySelector("#start"));
await wait(2600);
await page.type("#form input", "Yesterday I go to the beach with my friends.", { delay: 55 });
await wait(500);
await page.keyboard.press("Enter");
await page.waitForSelector(".correction", { timeout: 8000 });
await wait(4200);
await clickText("Como responder?");
await page.waitForSelector(".suggestions .option", { timeout: 8000 });
await wait(2200);
await clickText("Mais uma sugestão");
await wait(1800);
await page.type(".how-to-say input", "eu estava na praia e nadei no mar", { delay: 55 });
await wait(400);
await page.keyboard.press("Enter");
await page.waitForSelector(".option.own", { timeout: 8000 });
await wait(3200);
recording = false;
await loop;
fs.writeFileSync(path.join(out, "times.json"), JSON.stringify(times));
await browser.close();
stop();
console.log(n, "frames in", out);
process.exit(0);
// To turn the frames into the GIF (the durations come from times.json):
//   cd <frames dir> && node -e 'const t=require("./times.json"),f=require("fs").readdirSync(".").filter(x=>x.endsWith(".png")).sort();console.log(f.map((x,i)=>`file ${x}\nduration ${((t[i+1]??t[i]+2500)-t[i])/1000}`).join("\n")+`\nfile ${f.at(-1)}`)' > list.txt
//   ffmpeg -f concat -safe 0 -i list.txt -vf "fps=10,scale=760:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle" demo.gif
