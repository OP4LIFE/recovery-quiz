// Injected into the page by us05_acceptance_test.go, after main.js, in a
// headless browser, with the page in a 360 px wide iframe (framePath in
// browser_test.go). It takes the whole quiz by clicking the real buttons,
// measures every screen it passes (start, each question, result) and posts
// what it measured as JSON to the frame page, where the Go test reads it and
// decides.
//
// ?pick=first|last|middle chooses which option to tap, so that different
// runs take different paths. Question texts are read from the page, never
// written here.
//
// ?lang=sl takes the quiz in that language (US-20): the walk taps its
// button on the start screen first. Every screen reports the page's
// language and the languages of the medical notes it shows.
//
// From the result, it goes back (US-18): Change answers, then Back to the
// first question, measuring each ("back n", n questions before it), then
// taps the marked answers forward to the result again.
//
// On the result, it shares and copies the summary (US-19) through stand-ins
// for the share sheet and the clipboard, records what they were handed and
// whether any request left the page meanwhile, and measures the screen
// again ("result shared").

const params = new URLSearchParams(location.search);
const pick = params.get("pick") || "first";
const lang = params.get("lang") || "";
const $ = (id) => document.getElementById(id);

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// until waits for cond() to be true, or fails after a while.
async function until(what, cond) {
  for (let i = 0; i < 500; i++) {
    if (cond()) {
      return;
    }
    await sleep(10);
  }
  throw new Error(`timed out waiting for ${what}`);
}

function shown(e) {
  const r = e.getBoundingClientRect();
  return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility !== "hidden";
}

function describe(e) {
  const text = (e.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40);
  return `<${e.tagName.toLowerCase()}${e.id ? "#" + e.id : ""}${e.className ? "." + String(e.className).replace(/\s+/g, ".") : ""}> ${text}`;
}

function box(e) {
  const r = e.getBoundingClientRect();
  return { what: describe(e), left: r.left, right: r.right, width: r.width, height: r.height };
}

// measure records the screen as it is now.
function measure(name) {
  const doc = document.documentElement;
  const all = [...document.body.querySelectorAll("*")].filter(shown);
  const targets = all.filter((e) => e.matches("button, a[href], input, select, textarea, summary, [role=button], [tabindex]:not([tabindex='-1'])"));
  const texts = all.filter((e) => [...e.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.textContent.trim() !== ""));
  return {
    name,
    viewport: window.innerWidth,
    clientWidth: doc.clientWidth,
    scrollWidth: Math.max(doc.scrollWidth, document.body.scrollWidth),
    targets: targets.map(box),
    boxes: all.map(box),
    texts: texts.map((e) => ({ what: describe(e), px: parseFloat(getComputedStyle(e).fontSize) })),
    question: $("question-screen").hidden ? "" : $("question-text").textContent,
    marked: $("question-screen").hidden ? "" : markedLabel(),
    backButton: shown($("back-button")) ? box($("back-button")) : null,
    result: $("result-screen").hidden ? null : measureResult(),
    language: doc.lang,
    title: document.title,
    notes: [...document.querySelectorAll(".disclaimer")].filter(shown).map((e) => e.lang),
  };
}

// measureResult reads the result's details as shown (US-07, US-08): each
// area's name, score and bar, and each suggestion with its reasons.
function measureResult() {
  return {
    areas: [...$("result-areas").children].map((li) => {
      const bar = li.querySelector("meter");
      return {
        name: li.querySelector(".area-head span").textContent,
        score: li.querySelector(".area-score").textContent,
        bar: bar ? { value: bar.value, max: bar.max, width: bar.getBoundingClientRect().width, height: bar.getBoundingClientRect().height } : null,
      };
    }),
    suggestions: [...$("result-suggestions").children].map((li) => ({
      text: (li.querySelector(".suggestion-text") || li).textContent,
      because: li.querySelector(".because") ? li.querySelector(".because").textContent : "",
    })),
  };
}

function markedLabel() {
  const b = $("options").querySelector('button[aria-pressed="true"]');
  return b ? b.textContent : "";
}

function choose(options) {
  switch (pick) {
    case "last":
      return options.at(-1);
    case "middle":
      return options[Math.floor(options.length / 2)];
    default:
      return options[0];
  }
}

// US-19: stand-ins for the device's share sheet and clipboard, so the walk
// can see what the page hands them. main.js looks them up on every render
// and click, so installing them before the result is enough.
const handed = { shares: [], copies: [] };
Object.defineProperty(navigator, "share", { configurable: true, value: async (data) => void handed.shares.push(data) });
Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (text) => void handed.copies.push(text) } });

// requests is how many requests the page has made so far (fetch, XHR,
// beacons, images…).
const requests = () => performance.getEntriesByType("resource").length;

// shareResult taps Share, then Copy result, and reports what was handed
// over and how many requests were made meanwhile.
async function shareResult() {
  const before = requests();
  const shareShown = shown($("share-button"));
  $("share-button").click();
  await until("the share sheet", () => handed.shares.length === 1);
  $("copy-button").click();
  await until("the copy", () => handed.copies.length === 1 && !$("share-status").hidden);
  await sleep(200);
  const data = handed.shares[0];
  const kept = Object.keys(localStorage).map((k) => localStorage.getItem(k)).filter(Boolean);
  const exposes = (s) => kept.some((v) => String(s).includes(v));
  return {
    shareShown,
    keys: Object.keys(data).sort(),
    title: data.title,
    text: data.text,
    copied: handed.copies[0],
    status: $("share-status").textContent,
    requests: requests() - before,
    keptSession: kept.length > 0,
    exposesSession: exposes(data.title) || exposes(data.text) || exposes(handed.copies[0]) || exposes(JSON.stringify(data)),
  };
}

async function walk() {
  const screens = [];
  await until("the start screen", () => !$("start-screen").hidden && !$("start-button").disabled);
  if (lang) {
    $(`language-${lang}`).click();
    await until(`the start screen in ${lang}`, () => document.documentElement.lang === lang);
  }
  screens.push(measure("start"));

  $("start-button").click();
  await until("the first question", () => !$("question-screen").hidden && $("options").children.length > 0);
  for (let n = 1; !$("question-screen").hidden; n++) {
    if (n > 20) {
      throw new Error("more than 20 questions");
    }
    const screen = measure(`question ${n}`);
    const option = choose([...$("options").children]);
    screen.tapped = option.textContent;
    screens.push(screen);
    const before = $("progress").textContent;
    option.click();
    await until(`the step after question ${n}`, () => !$("result-screen").hidden || ($("progress").textContent !== before && !$("options").children[0].disabled));
  }
  await until("the result", () => $("result-total").textContent !== "" && $("result-areas").children.length > 0);
  screens.push(measure("result"));

  // US-19: share and copy the summary.
  const share = await shareResult();
  screens.push(measure("result shared"));

  // US-18: Change answers, then Back to the first question.
  const atQuestion = (what) => until(what, () => !$("question-screen").hidden && $("options").children.length > 0 && !$("options").children[0].disabled && markedLabel() !== "");
  $("change-button").click();
  await atQuestion("the last question again");
  for (let n = 0; ; n++) {
    if (n > 20) {
      throw new Error("Back went on for more than 20 questions");
    }
    const answered = $("progress").textContent;
    screens.push(measure(`back ${Number(answered.match(/\d+/)[0]) - 1}`));
    if (!shown($("back-button"))) {
      break;
    }
    $("back-button").click();
    await until(`the question before, from ${answered}`, () => $("progress").textContent !== answered && markedLabel() !== "" && !$("options").children[0].disabled);
  }
  // Forward again through the marked answers, to the result.
  for (let n = 0; $("result-screen").hidden; n++) {
    if (n > 20) {
      throw new Error("more than 20 questions forward");
    }
    const answered = $("progress").textContent;
    $("options").querySelector('button[aria-pressed="true"]').click();
    await until(`the step after ${answered}`, () => !$("result-screen").hidden || ($("progress").textContent !== answered && !$("options").children[0].disabled));
  }
  await until("the result again", () => $("result-total").textContent !== "" && !$("change-button").disabled);
  screens.push(measure("result again"));
  return { pick, lang, screens, share };
}

function report(data) {
  parent.postMessage(JSON.stringify(data), location.origin);
}

walk().then(report, (err) => report({ pick, lang, error: String(err && err.stack ? err.stack : err) }));
