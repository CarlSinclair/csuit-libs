import { createReadStream, existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { gunzipSync } from "node:zlib";

const COMMIT = "c2e03f26442ab2e4b9e14c3919a85eede2f86d84";
const SOURCE = `https://raw.githubusercontent.com/dkaraush/tinyasr/${COMMIT}/`;
const PACKS = {
  "en-ru-uk": "en ru uk",
  "en-es-it-pt": "es it pt",
  "fr-de": "fr de",
  "nl-sv-no-da-is-af": "nl sv no da is af",
  "pl-cs-sk": "pl cs sk",
  "bg-sr-hr-bs-sl-mk": "bg sr hr bs sl mk",
  "hu-fi-et": "hu fi et",
  "tr-az": "tr az",
  "kk-ky": "kk ky",
  "id-ms": "id ms",
  "hi-mr-ur": "hi mr ur",
  "gu-bn-pa-si-or-as": "gu bn pa si or as",
  "ta-te-kn-ml": "ta te kn ml",
  "th-lo": "th lo",
  "en-km": "km",
  ar: "ar",
  fa: "fa",
  he: "he",
  ja: "ja",
  ko: "ko",
  my: "my",
  uz: "uz",
  vi: "vi",
  zh: "zh",
};
const RATE = 16000;
const BEAM = 4;
const LONGEST_CUE = 6;
const WIDEST_CUE = 84;
const LONGEST_GAP = 1;
const UNSUPPORTED = 3;

const [lang = "", pcmPath, cacheDir, outPath] = process.argv.slice(2);
const pack = Object.keys(PACKS).find((k) => PACKS[k].split(" ").includes(lang));
if (!pack) {
  console.error(`transcribe: no TinyASR model for language "${lang}"`);
  process.exit(UNSUPPORTED);
}

async function fetchFile(name) {
  const path = join(cacheDir, name.replaceAll("/", "_"));
  if (!existsSync(path)) {
    const res = await fetch(SOURCE + name);
    if (!res.ok) throw new Error(`download ${name}: status ${res.status}`);
    mkdirSync(cacheDir, { recursive: true });
    writeFileSync(path + ".part", Buffer.from(await res.arrayBuffer()));
    renameSync(path + ".part", path);
  }
  const raw = readFileSync(path);
  return name.endsWith(".gz") ? gunzipSync(raw) : raw;
}

const wasm = await WebAssembly.instantiate(await fetchFile("web/tinyasr.wasm"), {
  env: { now: () => performance.now() / 1000 },
});
const x = wasm.instance.exports;
const bytes = () => new Uint8Array(x.memory.buffer);

function text(p) {
  if (!p) return "";
  const m = bytes();
  return new TextDecoder().decode(m.slice(p, m.indexOf(0, p)));
}

function withBytes(data, use) {
  const p = x.tinyasr_alloc(data.length);
  bytes().set(data, p);
  try {
    return use(p, data.length);
  } finally {
    x.tinyasr_dealloc(p, data.length);
  }
}

function withError(make) {
  return withBytes(new Uint8Array(512), (err, n) => {
    const p = make(err, n);
    if (!p) throw new Error(text(err) || "TinyASR gave no reason");
    return p;
  });
}

const recognizer = await fetchFile(`models/${pack}.tzf.gz`);
const vad = await fetchFile("models/silero_vad.onnx.gz");
const models = withBytes(recognizer, (a, an) =>
  withBytes(vad, (v, vn) => withError((e, en) => x.tinyasr_load(a, an, v, vn, e, en))),
);
const file = withBytes(new TextEncoder().encode(lang + "\0"), (l) =>
  withError((e, en) => x.tinyasr_file_new(models, l, BEAM, e, en)),
);

const words = [];
function drain() {
  for (let p; (p = x.tinyasr_file_next(file)); ) words.push(...JSON.parse(text(p)));
}

let seconds = 0;
let rest = Buffer.alloc(0);
for await (const chunk of createReadStream(pcmPath, { highWaterMark: RATE * 2 * 5 })) {
  const data = Buffer.concat([rest, chunk]);
  const count = data.length >> 1;
  rest = data.subarray(count * 2);
  if (!count) continue;
  const samples = new Float32Array(count);
  for (let i = 0; i < count; i++) samples[i] = data.readInt16LE(i * 2) / 32768;
  withBytes(new Uint8Array(samples.buffer), (p) => x.tinyasr_file_push(file, p, count));
  seconds += count / RATE;
  drain();
}
x.tinyasr_file_finish(file);
drain();

function stamp(t) {
  const ms = Math.round(t * 1000);
  const two = (n) => String(n).padStart(2, "0");
  return `${two(Math.floor(ms / 3600000))}:${two(Math.floor(ms / 60000) % 60)}:${two(Math.floor(ms / 1000) % 60)}.${String(ms % 1000).padStart(3, "0")}`;
}

const cues = [];
let cue = null;
for (const w of words) {
  if (!w.text.trim()) continue;
  const glue = w.join ? "" : " ";
  const full =
    cue &&
    !w.join &&
    (/[.?!。？！…]["'”’)]*$/.test(cue.text) ||
      w.end - cue.start > LONGEST_CUE ||
      cue.text.length + w.text.length >= WIDEST_CUE ||
      w.start - cue.end > LONGEST_GAP);
  if (!cue || full) {
    cue = { start: w.start, end: w.end, text: w.text.trim() };
    cues.push(cue);
  } else {
    cue.text += glue + w.text.trim();
    cue.end = w.end;
  }
}
const body = cues
  .filter((c) => c.end > c.start)
  .map((c) => `${stamp(c.start)} --> ${stamp(c.end)}\n${c.text.replaceAll("-->", "->")}\n\n`)
  .join("");
writeFileSync(outPath, "WEBVTT\n\n" + body);
console.error(`transcribe: ${lang} ${Math.round(seconds)} s of audio, ${words.length} words, ${cues.length} cues`);
