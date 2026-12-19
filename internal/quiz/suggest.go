package quiz

import "sort"

// A result always has MinSuggestions to MaxSuggestions suggestions (US-08).
const (
	MinSuggestions = 2
	MaxSuggestions = 3
)

// Suggestion is one practical tip in a result, with the answers that led to
// it (US-08).
type Suggestion struct {
	// ID is a stable code for the suggestion, so a client can show its own
	// wording or a translation (US-20). Never rename or remove a released one.
	ID string `json:"id"`
	// Text is the suggestion in the session's language (US-20): English as
	// Suggestions makes it, Bank.LocalizeResult swaps it.
	Text string `json:"text"`
	// Because lists the answers that triggered the suggestion, in the order
	// of the quiz. It is never empty.
	Because []Reason `json:"because"`
}

// Reason is one answer that led to a suggestion.
type Reason struct {
	QuestionID string `json:"questionId"`
	// Answer is the option value the user gave.
	Answer string `json:"answer"`
	// Text quotes the question's topic and the chosen option's label, for
	// example "Sleep per night: Under 6 hours", in the session's language.
	Text string `json:"text"`
}

// rule turns answers into a suggestion.
//
// A tag rule (Tags set) fires when any answer on the user's path carries one
// of its tags; those answers are its reasons. A fallback rule (no Tags) is
// only used to reach MinSuggestions when too few tag rules fire, for
// example when almost every answer is already good.
type rule struct {
	ID   string
	Area Area
	Tags []Tag
	// Text is the suggestion in English, TextSL in Slovenian (US-20).
	Text   string
	TextSL string
}

// suggestionRules are all the rules, in a fixed order that also breaks ties
// when ranking (US-13). Texts are general habits only: no diagnoses,
// medication, supplements or doses (a test checks). Every tag in KnownTags
// has a rule and every area has a fallback (tests check both).
//
// Rule IDs are sent to clients: never rename or remove a released one.
var suggestionRules = []rule{
	// --- Sleep ---
	{ID: "sleep_duration", Area: AreaSleep, Tags: []Tag{TagShortSleep},
		Text:   "Pick a fixed bedtime that leaves room for 7–9 hours of sleep, and keep it on weekends too.",
		TextSL: "Določite stalno uro za spanje, ki vam pusti 7–9 ur spanca, in se je držite tudi ob koncih tedna."},
	{ID: "sleep_environment", Area: AreaSleep, Tags: []Tag{TagPoorSleepQuality},
		Text:   "Keep your bedroom dark, quiet and cool, and follow the same short wind-down routine each night.",
		TextSL: "Naj bo spalnica temna, tiha in hladna, in vsak večer ponovite isto kratko rutino za umiritev."},
	{ID: "screens_off", Area: AreaSleep, Tags: []Tag{TagScreensBeforeBed},
		Text:   "Put screens away 30–60 minutes before bed; read, stretch gently or listen to something calm instead.",
		TextSL: "Zaslone odložite 30–60 minut pred spanjem; namesto tega berite, se nežno raztezajte ali poslušajte kaj umirjenega."},

	// --- Training ---
	{ID: "start_moving", Area: AreaTraining, Tags: []Tag{TagNoTraining},
		Text:   "Start with two short, easy sessions a week, such as a brisk walk or a bike ride, and build up slowly.",
		TextSL: "Začnite z dvema kratkima, lahkima vadbama na teden, na primer z živahnim sprehodom ali vožnjo s kolesom, in počasi stopnjujte."},
	{ID: "lighter_weeks", Area: AreaTraining, Tags: []Tag{TagHighTrainingVolume},
		Text:   "Every few weeks, plan an easier week with fewer or shorter sessions, so the volume does not outrun your recovery.",
		TextSL: "Vsakih nekaj tednov si načrtujte lažji teden z manj ali krajšimi treningi, da obseg ne prehiti regeneracije."},
	{ID: "rest_days", Area: AreaTraining, Tags: []Tag{TagNoRestDays},
		Text:   "Plan at least one full rest day a week; your body adapts to training while it rests.",
		TextSL: "Načrtujte vsaj en cel dan počitka na teden; telo se na trening prilagaja med počitkom."},
	{ID: "easier_sessions", Area: AreaTraining, Tags: []Tag{TagHighIntensity},
		Text:   "Keep most sessions at an easy, conversational pace and save hard efforts for one or two days a week.",
		TextSL: "Večino treningov opravite v lahkem tempu, pri katerem se še lahko pogovarjate, naporne pa prihranite za en ali dva dneva na teden."},
	{ID: "cool_down", Area: AreaTraining, Tags: []Tag{TagSkipsRecoveryRoutine},
		Text:   "Finish hard sessions with a 5–10 minute cool-down and keep the next day light.",
		TextSL: "Naporne treninge končajte s 5–10 minutami ohlajanja, naslednji dan pa naj bo lahek."},

	// --- Wellbeing ---
	{ID: "daily_energy", Area: AreaWellbeing, Tags: []Tag{TagLowEnergy},
		Text:   "Keep regular meal and sleep times, and get outside for a short walk during the day.",
		TextSL: "Jejte in spite ob rednih urah, čez dan pa pojdite na kratek sprehod na prostem."},
	{ID: "ease_soreness", Area: AreaWellbeing, Tags: []Tag{TagPersistentSoreness},
		Text:   "When soreness lingers, make the next sessions easier and raise your training load more gradually.",
		TextSL: "Ko bolečina v mišicah ne popusti, naj bodo naslednji treningi lažji, obremenitev pa povečujte bolj postopoma."},
	{ID: "small_joys", Area: AreaWellbeing, Tags: []Tag{TagLowMood},
		Text:   "Plan one small thing you enjoy every day, and spend some of it outdoors or with people you like.",
		TextSL: "Vsak dan si načrtujte eno majhno stvar, ki vas veseli, in del tega časa preživite na prostem ali z ljudmi, ki jih imate radi."},

	// --- Stress ---
	{ID: "calm_minutes", Area: AreaStress, Tags: []Tag{TagHighStress},
		Text:   "Set aside a few minutes every day for something that calms you, such as slow breathing or a quiet walk.",
		TextSL: "Vsak dan si vzemite nekaj minut za nekaj, kar vas pomiri, na primer za počasno dihanje ali miren sprehod."},
	{ID: "plan_downtime", Area: AreaStress, Tags: []Tag{TagLittleDowntime},
		Text:   "Put time to unwind in your calendar, like a hobby or time with friends, and treat it as fixed.",
		TextSL: "Čas za sprostitev, na primer za hobi ali druženje s prijatelji, si vpišite v koledar in ga obravnavajte kot stalno obveznost."},

	// --- Fallbacks, one per area ---
	{ID: "keep_sleep", Area: AreaSleep,
		Text:   "Keep your sleep habits steady: regular bed and wake times do most of the work.",
		TextSL: "Ohranite stalne spalne navade: največ naredijo redne ure odhoda v posteljo in vstajanja."},
	{ID: "keep_training", Area: AreaTraining,
		Text:   "Keep your training balanced: mix easy and hard days and change your load step by step.",
		TextSL: "Ohranite uravnotežen trening: izmenjujte lahke in naporne dneve in obremenitev spreminjajte postopoma."},
	{ID: "keep_wellbeing", Area: AreaWellbeing,
		Text:   "Keep checking in with how you feel and ease off for a day or two when you feel run down.",
		TextSL: "Še naprej spremljajte, kako se počutite, in si vzemite dan ali dva bolj umirjeno, ko ste izčrpani."},
	{ID: "keep_stress", Area: AreaStress,
		Text:   "Keep protecting your time to unwind, especially in busy weeks.",
		TextSL: "Še naprej si varujte čas za sprostitev, posebej v napornih tednih."},
}

// Suggestions picks MinSuggestions to MaxSuggestions suggestions for a
// finished run (US-08). It fails with ErrNotFinished while questions remain.
// Like Score it only reads the run, and the same answers always give the
// same suggestions (US-13).
//
// The rules, in order:
//
//  1. Every tag rule with a matching answer fires.
//  2. Fired rules are ranked: weakest area first (lowest area score, then
//     the order of Areas); within an area, the rule whose answers lost the
//     most points first; then the order of suggestionRules.
//  3. The top MaxSuggestions are kept.
//  4. If fewer than MinSuggestions fired, fallback rules fill the gap, for
//     the weakest areas without a suggestion yet. A fallback's reasons are
//     the area's answers that lost points or, if none did, all of the area's
//     answers.
func (r *Run) Suggestions() ([]Suggestion, error) {
	score, err := r.Score()
	if err != nil {
		return nil, err
	}
	areaScore := make(map[Area]int, len(score.Areas))
	for _, as := range score.Areas {
		areaScore[as.Area] = as.Score
	}
	areaRank := make(map[Area]int, len(Areas))
	for i, a := range Areas {
		areaRank[a] = i
	}
	weaker := func(a, b Area) bool {
		if areaScore[a] != areaScore[b] {
			return areaScore[a] < areaScore[b]
		}
		return areaRank[a] < areaRank[b]
	}

	given := r.givenAnswers()

	type fired struct {
		order int // index in suggestionRules
		rule  rule
		lost  int
		from  []givenAnswer
	}
	var hits []fired
	for i, ru := range suggestionRules {
		if len(ru.Tags) == 0 {
			continue
		}
		f := fired{order: i, rule: ru}
		for _, g := range given {
			if g.hasAnyTag(ru.Tags) {
				f.from = append(f.from, g)
				f.lost += g.lost()
			}
		}
		if len(f.from) > 0 {
			hits = append(hits, f)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.rule.Area != b.rule.Area {
			return weaker(a.rule.Area, b.rule.Area)
		}
		if a.lost != b.lost {
			return a.lost > b.lost
		}
		return a.order < b.order
	})
	if len(hits) > MaxSuggestions {
		hits = hits[:MaxSuggestions]
	}

	out := make([]Suggestion, 0, MaxSuggestions)
	covered := make(map[Area]bool, len(Areas))
	for _, h := range hits {
		out = append(out, newSuggestion(h.rule, h.from))
		covered[h.rule.Area] = true
	}

	if len(out) < MinSuggestions {
		areas := append([]Area(nil), Areas...)
		sort.SliceStable(areas, func(i, j int) bool { return weaker(areas[i], areas[j]) })
		for _, area := range areas {
			if len(out) >= MinSuggestions {
				break
			}
			if covered[area] {
				continue
			}
			ru, ok := fallbackFor(area)
			if !ok {
				continue // a test makes sure every area has one
			}
			var weak, all []givenAnswer
			for _, g := range given {
				if g.question.Area != area {
					continue
				}
				all = append(all, g)
				if g.lost() > 0 {
					weak = append(weak, g)
				}
			}
			from := weak
			if len(from) == 0 {
				from = all
			}
			if len(from) == 0 {
				continue // Score already refuses an area with no answers
			}
			out = append(out, newSuggestion(ru, from))
			covered[area] = true
		}
	}
	return out, nil
}

// fallbackFor is the fallback rule of area.
func fallbackFor(area Area) (rule, bool) {
	for _, ru := range suggestionRules {
		if len(ru.Tags) == 0 && ru.Area == area {
			return ru, true
		}
	}
	return rule{}, false
}

// givenAnswer is a recorded answer with its question and option looked up.
type givenAnswer struct {
	question Question
	option   Option
}

// lost is how many points short of the best answer this answer is.
func (g givenAnswer) lost() int { return g.question.MaxPoints() - g.option.Points }

func (g givenAnswer) hasAnyTag(tags []Tag) bool {
	for _, have := range g.option.Tags {
		for _, want := range tags {
			if have == want {
				return true
			}
		}
	}
	return false
}

// reason quotes the answer in English; LocalizeResult quotes it in another
// language the same way.
func (g givenAnswer) reason() Reason {
	return Reason{
		QuestionID: g.question.ID,
		Answer:     g.option.Value,
		Text:       reasonText(g.question, g.option, English),
	}
}

// givenAnswers looks up the question and option of every answer, in the
// order of the quiz (inBankOrder).
func (r *Run) givenAnswers() []givenAnswer {
	out := make([]givenAnswer, 0, len(r.answers))
	for _, a := range r.inBankOrder() {
		q, _ := r.bank.Question(a.QuestionID) // Submit only records known questions
		o, _ := q.Option(a.Value)             // and known options.
		out = append(out, givenAnswer{question: q, option: o})
	}
	return out
}

func newSuggestion(ru rule, from []givenAnswer) Suggestion {
	s := Suggestion{ID: ru.ID, Text: ru.Text, Because: make([]Reason, len(from))}
	for i, g := range from {
		s.Because[i] = g.reason()
	}
	return s
}
