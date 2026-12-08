// Smoke test: drives the built page in headless Chrome against a scripted fake
// server (e2e/server.mjs). Run with: npm run build && npm run e2e
// Set CHROME to the browser binary if it is not /usr/bin/google-chrome.
import puppeteer from "puppeteer-core";
import { ready, stop, log } from "./server.mjs";
await ready;
const browser = await puppeteer.launch({ executablePath: process.env.CHROME || "/usr/bin/google-chrome", headless: "new",
  args: ["--no-sandbox", "--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--autoplay-policy=no-user-gesture-required"] });
const errors = [];
const check = (ok, name) => { console.log((ok ? "ok   " : "FALHA ") + name); if (!ok) process.exitCode = 1; };
const page = await browser.newPage();
await page.setViewport({ width: 1100, height: 800 });
page.on("pageerror", (e) => errors.push("pageerror: " + e.message));
page.on("console", (m) => { if (m.type() === "error") errors.push("console: " + m.text()); });
const txt = (sel) => page.$eval(sel, (e) => e.textContent).catch(() => null);
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const clickText = async (t) => { const h = await page.evaluateHandle((t) => [...document.querySelectorAll("button, summary, a")].find((b) => b.textContent.includes(t)), t); await h.asElement().click(); };

await page.goto("http://localhost:8099/", { waitUntil: "networkidle0" });
check((await txt("#start h2")) === "Pronto para conversar?", "tela inicial");
await page.screenshot({ path: new URL("./1-start.png", import.meta.url).pathname });
await clickText("Começar");
await page.waitForFunction(() => !document.querySelector("#start"), { timeout: 5000 });
await page.waitForFunction(() => document.querySelector(".dot.on"), { timeout: 5000 });
check(true, "microfone aberto e conectado");
check((await page.$$eval("#modo option", (o) => o.length)) === 2, "modos carregados");

await page.type("#form input", "Hello teacher");
await page.keyboard.press("Enter");
await page.waitForSelector(".msg.prof .frase", { timeout: 5000 });
check((await page.$$eval(".msg.prof .frase", (e) => e.length)) === 3, "resposta dividida em 3 frases clicáveis");
check((await txt(".msg.prof .fontes"))?.includes("Aula 1.pdf"), "fontes");
check((await txt(".msg.prof .tempos"))?.includes("pensar 0,9 s"), "tempos");
check((await page.$$eval(".msg.prof .tempos", (e) => e.map((x) => x.textContent).join("|"))).includes("adiantado: tradução 1,2 s"), "linha de adiantamento");
check(!!(await page.$(".correcao")), "correção (texto digitado, sem bolha própria)");
await clickText("🇧🇷 Tradução");
await page.waitForSelector(".msg.prof .traducao", { timeout: 3000 });
check((await txt(".msg.prof .traducao")) === "Legal! Você nadou? Conte mais.", "tradução adiantada");
await clickText("💡 Como responder?");
await page.waitForSelector(".sugestoes .opcao");
check((await page.$$eval(".sugestoes .opcao", (e) => e.length)) === 2, "2 sugestões adiantadas");
await clickText("✍️ Usar");
check((await page.$eval("#form input", (e) => e.value)) === "Yes, I did.", "Usar preenche a caixa");

// falar segurando o botão
await page.$eval("#form input", (e) => e.blur());
const mic = await page.$("#mic"); const box = await mic.boundingBox();
await page.mouse.move(box.x + 20, box.y + 20); await page.mouse.down(); await wait(700);
check(await page.$eval("#mic", (e) => e.classList.contains("rec")), "gravando ao segurar");
await page.mouse.up();
await page.waitForFunction(() => document.querySelectorAll(".msg.me").length >= 1, { timeout: 5000 });
check(!!(await page.$(".msg.me .suspect")), "transcrição com palavra suspeita");
await page.waitForFunction(() => document.querySelectorAll(".correcao").length === 2, { timeout: 5000 });
check(log.includes("pcm:true"), "áudio do microfone chegou ao servidor");

await clickText("Mãos livres");
await page.waitForFunction(() => document.querySelector("#maos").textContent.includes("ligado"));
check(await page.$eval("#mic", (e) => e.disabled), "mãos livres desliga o botão");
await clickText("Mãos livres");
await clickText("Treino de pronúncia");
await page.waitForSelector(".card .sentence");
check((await txt(".card .sentence")) === "I would like a coffee.", "treino de pronúncia");
await clickText("Ajustes");
await clickText("Modo rápido");
await wait(200);
check((await txt("#status"))?.startsWith("Modo rápido"), "modo rápido");
check(log.includes("settings"), "chaves enviadas");
await page.select("#modo", "restaurante");
check((await txt(".divisor")) === "Modo: No restaurante" && log.includes("mode"), "troca de modo");
await page.waitForSelector("header .revisar");
check((await txt("header .revisar"))?.includes("Revisar (2)"), "botão de revisão com a contagem");
await clickText("Revisar (2)");
await page.waitForSelector(".revisao .frente.errada");
check((await txt(".revisao .frente")) === "I go yesterday", "revisão: frente do erro");
await clickText("Mostrar resposta");
check((await txt(".revisao .verso")) === "I went yesterday", "revisão: resposta");
await clickText("Lembrei");
await page.waitForFunction(() => document.querySelector(".revisao .frente")?.textContent === "praia");
check((await page.$$eval(".revisao .hint", (e) => e.map((x) => x.textContent).join(" "))).includes("Volta em 3 dias"), "revisão: próxima data");
await clickText("Mostrar resposta");
await clickText("Errei");
await page.waitForFunction(() => document.querySelector(".revisao .frente")?.textContent === "Revisão feita!");
check(log.includes("grade:1") && log.includes("grade:2"), "revisão: notas enviadas");
await page.screenshot({ path: new URL("./2c-review.png", import.meta.url).pathname });
await clickText("Voltar para a aula");
await clickText("Progresso");
await page.waitForSelector(".progresso .numero");
check((await page.$$eval(".progresso .numero b", (e) => e.map((x) => x.textContent).join("|"))) === "3|9|2,2 h|80", "progresso: números");
check((await page.$$eval(".progresso .barra:not(.vazia)", (e) => e.length)) === 10, "progresso: barras das semanas");
await page.screenshot({ path: new URL("./2d-progress.png", import.meta.url).pathname });
await clickText("Fechar");
await clickText("Meus estudos");
await page.waitForSelector("#painel .material");
check((await txt("#painel .material b")) === "Aula 1.pdf" && (await page.$eval("#nivel", (e) => e.value)) === "B1", "meus estudos");
await page.waitForSelector("#painel .fato");
check((await txt("#painel .fato span")) === "The student works as a nurse." && (await txt("#painel .erro-repetido"))?.includes("3 vezes"), "memória: fatos e erros repetidos");
await page.screenshot({ path: new URL("./2b-memory.png", import.meta.url).pathname });
await clickText("Fechar");
await clickText("Encerrar aula");
await page.waitForSelector(".relatorio");
check((await txt(".relatorio .numeros")) === "12 min · 2 falas suas · 1 correção · 1 palavra nova" && (await txt(".relatorio .resumo")) === "Você contou da praia e foi bem.", "relatório da aula");
check(log.includes("end_lesson") && (await txt("#status"))?.startsWith("Aula encerrada"), "aula encerrada");
await page.screenshot({ path: new URL("./2-lesson.png", import.meta.url).pathname });

await page.goto("http://localhost:8099/dialogo", { waitUntil: "networkidle0" });
check((await txt(".dlg h1")) === "🎧 Diálogos", "página de diálogos");
await page.type("#inicio input", "entrevista de TI");
await clickText("Criar diálogo");
await page.waitForFunction(() => document.querySelectorAll(".fala").length === 2, { timeout: 5000 });
check((await page.$$eval(".pessoa", (e) => e.map((x) => x.textContent).join(","))) === "Sarah,Lucas", "elenco");
await clickText("🇧🇷 Tradução");
await page.waitForSelector(".fala .traducao");
check(true, "tradução da fala");
await wait(800);
await page.screenshot({ path: new URL("./3-dialogue.png", import.meta.url).pathname });
const real = errors.filter((e) => !e.includes("404")); // o favicon não existe
check(real.length === 0, "sem erros no console" + (real.length ? ": " + real.join(" | ") : ""));
console.log("mensagens recebidas:", [...new Set(log)].join(" "));
await browser.close(); stop();
