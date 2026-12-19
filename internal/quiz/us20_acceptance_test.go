package quiz

import (
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Acceptance tests for US-20: "Use the quiz in Slovenian or English"
// (docs/user-stories.md), the domain part, against the real question bank.
// Every path (allPaths) and every golden answer set (goldenAnswerSets) is
// shown in every language, so a new question, option, rule or language is
// covered without touching these tests.
//
// The language a session keeps, the API (POST /sessions {"language"}) and
// that no client header picks it (AC4) are checked in internal/api; the
// start screen's switch, the UI strings and the disclaimer in both
// languages in internal/frontend.

// AC1: every question and answer is shown in the chosen language. A step in
// a language carries the bank's texts in that language and nothing else
// differs from the English step: the same question, options, values,
// progress and Back.
func TestUS20_AC1_EveryQuestionAndAnswerInTheLanguage(t *testing.T) {
	bank := DefaultBank()
	for _, p := range allPaths(t, bank) {
		r, err := ResumeRun(bank, p.answers)
		if err != nil {
			t.Fatal(err)
		}
		steps := append([]Step(nil), p.steps...)
		// Answered questions shown again by Back (US-18) too.
		for _, a := range p.answers {
			s, err := r.Review(a.QuestionID)
			if err != nil {
				t.Fatal(err)
			}
			steps = append(steps, s)
		}
		for i, en := range steps {
			for _, l := range Languages {
				before := cloneStep(en)
				got := bank.LocalizeStep(en, l)
				if !reflect.DeepEqual(en, before) {
					t.Fatalf("%s: LocalizeStep changed its input", p)
				}
				checkLocalizedStep(t, bank, en, got, l)
				if t.Failed() {
					t.Fatalf("%s: step %d in %s", p, i, l)
				}
			}
		}
	}
}

// checkLocalizedStep checks that got is en with the texts of l.
func checkLocalizedStep(t *testing.T, bank *Bank, en, got Step, l Language) {
	t.Helper()
	if got.Done != en.Done || got.Progress != en.Progress || got.Back != en.Back {
		t.Errorf("%s step differs from English beyond its texts: %+v vs %+v", l, got, en)
	}
	if en.Question == nil {
		if got.Question != nil {
			t.Errorf("%s step has a question where the English one has none", l)
		}
		return
	}
	q, _ := bank.Question(en.Question.ID)
	g := got.Question
	if g.ID != en.Question.ID || g.Kind != en.Question.Kind || g.Answer != en.Question.Answer || len(g.Options) != len(en.Question.Options) {
		t.Fatalf("%s question differs from English beyond its texts: %+v vs %+v", l, g, en.Question)
	}
	if g.Text != q.TextIn(l) {
		t.Errorf("question %q in %s: text %q, want %q", q.ID, l, g.Text, q.TextIn(l))
	}
	if l != English && g.Text == q.Text {
		t.Errorf("question %q in %s is still in English: %q", q.ID, l, g.Text)
	}
	for i, o := range g.Options {
		if o.Value != en.Question.Options[i].Value {
			t.Errorf("question %q in %s: option %d value %q, want %q", q.ID, l, i, o.Value, en.Question.Options[i].Value)
		}
		want, _ := q.Option(o.Value)
		if o.Label != want.LabelIn(l) {
			t.Errorf("question %q in %s: option %q label %q, want %q", q.ID, l, o.Value, o.Label, want.LabelIn(l))
		}
	}
}

func cloneStep(s Step) Step {
	if s.Question != nil {
		q := *s.Question
		q.Options = append([]ClientOption(nil), q.Options...)
		s.Question = &q
	}
	return s
}

// AC1: every result and suggestion is shown in the chosen language: each
// suggestion's text is its rule's text in that language, and each reason
// quotes the question's topic and the answer's label in it.
func TestUS20_AC1_EveryResultAndSuggestionInTheLanguage(t *testing.T) {
	bank := DefaultBank()
	for _, r := range goldenAnswerSets(t) {
		en, err := r.Result(ScoringVersion)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range Languages {
			got := bank.LocalizeResult(en, l)
			for _, s := range got.Suggestions {
				ru, _ := ruleWithID(s.ID)
				if s.Text != ru.textIn(l) {
					t.Errorf("%v in %s: suggestion %q text %q, want %q", r.Answers(), l, s.ID, s.Text, ru.textIn(l))
				}
				for _, rs := range s.Because {
					q, _ := bank.Question(rs.QuestionID)
					o, _ := q.Option(rs.Answer)
					if want := q.TopicIn(l) + ": " + o.LabelIn(l); rs.Text != want {
						t.Errorf("%v in %s: reason %q, want %q", r.Answers(), l, rs.Text, want)
					}
				}
			}
		}
	}
}

// AC1: the language is one of a fixed set of codes, and only those.
func TestUS20_AC1_LanguagesAreAFixedSet(t *testing.T) {
	if want := []Language{"en", "sl"}; !reflect.DeepEqual(Languages, want) {
		t.Errorf("Languages = %v, want %v: a language code is stored in sessions, never rename one", Languages, want)
	}
	if DefaultLanguage != English {
		t.Errorf("DefaultLanguage = %q; sessions stored before US-20 are English", DefaultLanguage)
	}
	for _, l := range Languages {
		if got, err := ParseLanguage(string(l)); err != nil || got != l {
			t.Errorf("ParseLanguage(%q) = %q, %v", l, got, err)
		}
	}
	for _, code := range []string{"", "EN", "Sl", "sl-SI", "en-GB", "de", " sl", "slv"} {
		if got, err := ParseLanguage(code); !errors.Is(err, ErrUnknownLanguage) || got != "" {
			t.Errorf("ParseLanguage(%q) = %q, %v; want ErrUnknownLanguage", code, got, err)
		}
	}
}

// AC2: the same answers give the same scores and suggestion IDs in both
// languages. A localized result is the English result with only its texts
// swapped: the total, label code, area scores, suggestion IDs, their order
// and the answers behind them are equal; in English nothing changes at all.
func TestUS20_AC2_LanguageNeverChangesAResult(t *testing.T) {
	bank := DefaultBank()
	for _, r := range goldenAnswerSets(t) {
		en, err := r.Result(ScoringVersion)
		if err != nil {
			t.Fatal(err)
		}
		if got := bank.LocalizeResult(en, English); !reflect.DeepEqual(got, en) {
			t.Fatalf("%v: the English result changed when localized to English:\n%+v\n%+v", r.Answers(), got, en)
		}
		for _, l := range Languages {
			got := bank.LocalizeResult(en, l)
			if !reflect.DeepEqual(got.Score, en.Score) || got.ScoringVersion != en.ScoringVersion {
				t.Errorf("%v: the score in %s is %+v, in English %+v", r.Answers(), l, got.Score, en.Score)
			}
			if !reflect.DeepEqual(withoutTexts(got.Suggestions), withoutTexts(en.Suggestions)) {
				t.Errorf("%v: the suggestions in %s differ beyond their texts:\n%+v\n%+v", r.Answers(), l, got.Suggestions, en.Suggestions)
			}
		}
		// The input is not modified: the English result is still English.
		if again, _ := r.Result(ScoringVersion); !reflect.DeepEqual(again, en) {
			t.Fatalf("%v: localizing changed the run's result", r.Answers())
		}
	}
}

// withoutTexts keeps what a language must not change: suggestion IDs and
// the answers behind them, in order.
func withoutTexts(ss []Suggestion) []Suggestion {
	out := make([]Suggestion, len(ss))
	for i, s := range ss {
		out[i] = Suggestion{ID: s.ID, Because: make([]Reason, len(s.Because))}
		for j, rs := range s.Because {
			out[i].Because[j] = Reason{QuestionID: rs.QuestionID, Answer: rs.Answer}
		}
	}
	return out
}

// AC3: every text exists in both languages. Every question text, topic,
// option label and suggestion text has an English and a Slovenian version;
// the Slovenian question texts, topics and suggestions are translations,
// not copies; topics stay unique in each language, so two quoted answers
// never look alike; and the Slovenian texts pass the same content rules as
// the English ones (general habits only, nothing personal).
func TestUS20_AC3_EveryTextInBothLanguages(t *testing.T) {
	check := func(where, en, sl string, mustDiffer bool) {
		t.Helper()
		if strings.TrimSpace(en) == "" || strings.TrimSpace(sl) == "" {
			t.Errorf("%s: English %q, Slovenian %q; both are needed", where, en, sl)
			return
		}
		if mustDiffer && en == sl {
			t.Errorf("%s: the Slovenian text is the English one: %q", where, sl)
		}
		for _, re := range []*regexp.Regexp{forbiddenContent, forbiddenContentSL} {
			if m := re.FindString(sl); m != "" {
				t.Errorf("%s: the Slovenian text contains forbidden word %q: %q", where, m, sl)
			}
		}
	}
	topics := make(map[string]string)
	for _, q := range DefaultBank().Questions() {
		check("question "+q.ID+" text", q.Text, q.TextSL, true)
		check("question "+q.ID+" topic", q.Topic, q.TopicSL, true)
		for _, o := range q.Options {
			// Some labels are numbers ("3", "1–2"), the same in both.
			check("question "+q.ID+" option "+o.Value, o.Label, o.LabelSL, false)
		}
		if other, dup := topics[q.TopicSL]; dup {
			t.Errorf("questions %q and %q share the Slovenian topic %q", other, q.ID, q.TopicSL)
		}
		topics[q.TopicSL] = q.ID
	}
	for _, ru := range suggestionRules {
		check("suggestion "+ru.ID, ru.Text, ru.TextSL, true)
	}
	// Scale labels keep their number first in both languages, so a scale
	// reads the same way round.
	for _, q := range DefaultBank().Questions() {
		if q.Kind != KindScale {
			continue
		}
		for _, o := range q.Options {
			if !strings.HasPrefix(o.LabelSL, o.Value+" ") {
				t.Errorf("question %q option %q: Slovenian label %q does not start with its number", q.ID, o.Value, o.LabelSL)
			}
		}
	}
}

// forbiddenContentSL is forbiddenContent for Slovenian: diagnoses,
// medication, supplements, doses (US-08) and personal data (US-01, US-09).
// Go's \w and \b are ASCII only, so the stems stop before a letter such as
// č, š or ž.
var forbiddenContentSL = regexp.MustCompile(`(?i)\b(` + strings.Join([]string{
	`diagnoz\w*`, `motnj\w*`, `bolez\w*`, `nespe\w*`, `apnej\w*`, `depres\w*`, `anksioz\w*`, `tesnob\w*`,
	`zdravil\w*`, `zdravlj\w*`, `tablet\w*`, `recept\w*`, `prehransk\w*`, `dopolnil\w*`, `odmer\w*`,
	`melatonin\w*`, `vitamin\w*`, `kofein\w*`, `alkohol\w*`,
	`ime`, `imena`, `priimek\w*`, `e-?po`, `starost\w*`, `rojst\w*`, `naslov\w*`, `telefonsk\w*`, `višin\w*`, `kilogram\w*`,
}, "|") + `)\b`)

// The Slovenian word list itself catches what it is meant to.
func TestForbiddenContentSLMatches(t *testing.T) {
	for _, s := range []string{"Ali imate diagnozo?", "Vzemite zdravila", "odmerek", "Vaše ime", "datum rojstva", "e-pošta", "Kakšna je vaša starost?"} {
		if !forbiddenContentSL.MatchString(s) {
			t.Errorf("forbiddenContentSL does not match %q", s)
		}
	}
	for _, s := range []string{"Koliko ur običajno spite na noč?", "zdravnik", "telefon, tablico ali računalnik", "imate"} {
		if m := forbiddenContentSL.FindString(s); m != "" {
			t.Errorf("forbiddenContentSL matches %q in %q", m, s)
		}
	}
}
