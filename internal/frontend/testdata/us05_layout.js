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

const pick = new URLSearchParams(location.search).get("pick") || "first";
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
    result: $("result-screen").hidden ? null : measureResult(),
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

async function walk() {
  const screens = [];
  await until("the start screen", () => !$("start-screen").hidden && !$("start-button").disabled);
  screens.push(measure("start"));

  $("start-button").click();
  await until("the first question", () => !$("question-screen").hidden && $("options").children.length > 0);
  for (let n = 1; !$("question-screen").hidden; n++) {
    if (n > 20) {
      throw new Error("more than 20 questions");
    }
    screens.push(measure(`question ${n}`));
    const before = $("progress").textContent;
    choose([...$("options").children]).click();
    await until(`the step after question ${n}`, () => !$("result-screen").hidden || ($("progress").textContent !== before && !$("options").children[0].disabled));
  }
  await until("the result", () => $("result-total").textContent !== "" && $("result-areas").children.length > 0);
  screens.push(measure("result"));
  return { pick, screens };
}

function report(data) {
  parent.postMessage(JSON.stringify(data), location.origin);
}

walk().then(report, (err) => report({ pick, error: String(err && err.stack ? err.stack : err) }));
