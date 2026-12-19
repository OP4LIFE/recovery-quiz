// The page's own texts in every language the quiz is in (US-20). Questions,
// answers and suggestions are not here: the server sends them in the
// session's language. This file has only the page around them: the start
// screen, buttons, headings, progress, errors and notices, and the lines
// the shared summary adds around the result (US-19). The medical
// note (US-09) is not here: it is static in index.html, once per language.
//
// Static elements carry data-i18n="key" and main.js sets their text from
// STRINGS; index.html holds the English text, which is what shows before
// the script runs.

// LANGUAGES are the API's language codes (quiz.Languages), in order.
export const LANGUAGES = ["en", "sl"];

// DEFAULT_LANGUAGE is the language when the browser prefers none of
// LANGUAGES, and of a session that has none.
export const DEFAULT_LANGUAGE = "en";

// pickLanguage is the first of the browser's preferred languages
// (main.js reads them in the browser only; they are never sent) that the quiz
// is in, or DEFAULT_LANGUAGE. "sl-SI" is Slovenian.
export function pickLanguage(preferred) {
  for (const tag of Array.isArray(preferred) ? preferred : []) {
    const base = String(tag).toLowerCase().split("-")[0];
    if (LANGUAGES.includes(base)) {
      return base;
    }
  }
  return DEFAULT_LANGUAGE;
}

// isLanguage reports whether code is one of LANGUAGES.
export function isLanguage(code) {
  return LANGUAGES.includes(code);
}

// STRINGS has every text of the page, by language and key. Every language
// has every key (a test checks).
export const STRINGS = {
  en: {
    title: "Recovery Quiz",
    languageEn: "English",
    languageSl: "Slovene",
    intro:
      "How well do you recover from training? Answer a few quick questions about your sleep, training, wellbeing and stress, and get an overall score, a score for each area and 2–3 tips to recover better.",
    timeEstimate: "Takes 2–3 minutes",
    noAccount: "No account, no sign-up",
    anonymous: "Anonymous: only your answers are kept, for 24 hours",
    start: "Start",
    starting: "Starting…",
    loading: "Loading your quiz…",
    retry: "Try again",
    back: "Back",
    resultTitle: "Your recovery score",
    areasTitle: "By area",
    suggestionsTitle: "What to work on",
    change: "Change answers",
    restart: "Start again",
    share: "Share",
    copy: "Copy result",
    print: "Print or save as PDF",
    shareHeadline: "My recovery score: {total}/100 ({label})",
    shareNote: "Not medical advice: this quiz does not replace a doctor's advice.",
    shareCopied: "Copied. Paste it wherever you want to keep or send it.",
    shareFailed: "Couldn't copy here. Use Print to save it as a PDF instead.",
    progress: "Question {n} of {total}",
    because: "Because you answered:",
    errorNetwork: "We couldn't reach the server. Check your connection and try again.",
    errorRateLimited: "Too many requests right now. Wait a moment and try again.",
    errorInternal: "Something went wrong on our side. Please try again.",
    errorInvalidOption: "That answer wasn't accepted. Please pick one of the options.",
    errorFallback: "Something went wrong. Please try again.",
    noticeSessionExpired: "Your earlier quiz has expired, so you're starting a new one.",
    noticeQuizMovedOn: "Your quiz had moved on, maybe in another tab. Here is where it is now.",
  },
  sl: {
    title: "Kviz o regeneraciji",
    languageEn: "Angleščina",
    languageSl: "Slovenščina",
    intro:
      "Kako dobro se regenerirate po treningu? Odgovorite na nekaj hitrih vprašanj o spanju, treningu, počutju in stresu ter dobite skupno oceno, oceno za vsako področje in 2–3 nasvete za boljšo regeneracijo.",
    timeEstimate: "Traja 2–3 minute",
    noAccount: "Brez računa in brez registracije",
    anonymous: "Anonimno: hranimo le vaše odgovore, 24 ur",
    start: "Začni",
    starting: "Začenjam …",
    loading: "Nalagam vaš kviz …",
    retry: "Poskusi znova",
    back: "Nazaj",
    resultTitle: "Vaša ocena regeneracije",
    areasTitle: "Po področjih",
    suggestionsTitle: "Na čem delati",
    change: "Spremeni odgovore",
    restart: "Začni znova",
    share: "Deli",
    copy: "Kopiraj rezultat",
    print: "Natisni ali shrani kot PDF",
    shareHeadline: "Moja ocena regeneracije: {total}/100 ({label})",
    shareNote: "To ni zdravniški nasvet: kviz ne nadomešča nasveta zdravnika.",
    shareCopied: "Kopirano. Prilepite ga, kamor ga želite shraniti ali poslati.",
    shareFailed: "Kopiranje tu ni mogoče. Namesto tega ga z gumbom za tiskanje shranite kot PDF.",
    progress: "Vprašanje {n} od {total}",
    because: "Ker ste odgovorili:",
    errorNetwork: "Strežnika ni bilo mogoče doseči. Preverite povezavo in poskusite znova.",
    errorRateLimited: "Trenutno je preveč zahtev. Počakajte trenutek in poskusite znova.",
    errorInternal: "Pri nas je šlo nekaj narobe. Poskusite znova.",
    errorInvalidOption: "Ta odgovor ni bil sprejet. Izberite eno od možnosti.",
    errorFallback: "Nekaj je šlo narobe. Poskusite znova.",
    noticeSessionExpired: "Vaš prejšnji kviz je potekel, zato začenjate novega.",
    noticeQuizMovedOn: "Vaš kviz je medtem napredoval, morda v drugem zavihku. Tu je, kjer je zdaj.",
  },
};

// t is the text for key in language, with {name} filled in from vars. An
// unknown language falls back to DEFAULT_LANGUAGE, an unknown key to the
// key itself, so a missing text shows up instead of disappearing.
export function t(language, key, vars = {}) {
  const table = STRINGS[language] || STRINGS[DEFAULT_LANGUAGE];
  const text = key in table ? table[key] : key;
  return text.replace(/\{(\w+)\}/g, (m, name) => (name in vars ? String(vars[name]) : m));
}
