package quiz

// A full run must ask between MinQuestions and MaxQuestions questions,
// branch questions included (US-02, US-03).
const (
	MinQuestions = 8
	MaxQuestions = 12
)

// Suggestion tags. Suggestion rules (US-08) refer to these constants, so a
// typo becomes a compile error instead of a rule that silently never fires.
const (
	TagShortSleep           Tag = "short_sleep"
	TagPoorSleepQuality     Tag = "poor_sleep_quality"
	TagScreensBeforeBed     Tag = "screens_before_bed"
	TagNoTraining           Tag = "no_training"
	TagHighTrainingVolume   Tag = "high_training_volume"
	TagNoRestDays           Tag = "no_rest_days"
	TagHighIntensity        Tag = "high_intensity"
	TagSkipsRecoveryRoutine Tag = "skips_recovery_routine"
	TagLowEnergy            Tag = "low_energy"
	TagPersistentSoreness   Tag = "persistent_soreness"
	TagLowMood              Tag = "low_mood"
	TagHighStress           Tag = "high_stress"
	TagLittleDowntime       Tag = "little_downtime"
)

// KnownTags lists every tag the content may use, in a fixed order.
var KnownTags = []Tag{
	TagShortSleep, TagPoorSleepQuality, TagScreensBeforeBed,
	TagNoTraining, TagHighTrainingVolume, TagNoRestDays, TagHighIntensity, TagSkipsRecoveryRoutine,
	TagLowEnergy, TagPersistentSoreness, TagLowMood,
	TagHighStress, TagLittleDowntime,
}

// Branch triggers (US-03): the answers to training_sessions that lead to
// follow-up questions.
var (
	// trainsAtAll asks about intensity and recovery only of people who train.
	trainsAtAll = []string{"1_2", "3", "4_5", "6_plus"}
	// trainsOften asks about rest days only of people who train 4+ times a week.
	trainsOften = []string{"4_5", "6_plus"}
)

// defaultQuestions is the question set, in the order it is asked. A question
// with ShowIf is a follow-up and is skipped unless its trigger answer was
// given; every path through it must still have MinQuestions-MaxQuestions
// questions (the US-03 acceptance tests walk every path).
//
// IDs and option values are stored in sessions: never rename or remove one
// that has been released. Add new ones instead.
//
// Content rules: general habits only. No diagnoses, medication, supplements,
// doses or personal data (US-08, US-09).
func defaultQuestions() []Question {
	return []Question{
		// --- Sleep ---
		{
			ID:      "sleep_hours",
			Topic:   "Sleep per night",
			TopicSL: "Spanje na noč",
			Area:    AreaSleep,
			Kind:    KindSingleChoice,
			Text:    "On a typical night, how many hours do you sleep?",
			TextSL:  "Koliko ur običajno spite na noč?",
			Options: []Option{
				{Value: "under_6", Label: "Under 6 hours", LabelSL: "Manj kot 6 ur", Points: 0, Tags: []Tag{TagShortSleep}},
				{Value: "6_to_7", Label: "6–7 hours", LabelSL: "6–7 ur", Points: 1, Tags: []Tag{TagShortSleep}},
				{Value: "7_to_9", Label: "7–9 hours", LabelSL: "7–9 ur", Points: 3},
				{Value: "over_9", Label: "More than 9 hours", LabelSL: "Več kot 9 ur", Points: 2},
			},
		},
		{
			ID:      "sleep_quality",
			Topic:   "Sleep quality",
			TopicSL: "Kakovost spanja",
			Area:    AreaSleep,
			Kind:    KindScale,
			Text:    "How would you rate the quality of your sleep?",
			TextSL:  "Kako bi ocenili kakovost svojega spanja?",
			Options: []Option{
				{Value: "1", Label: "1 – Very poor", LabelSL: "1 – Zelo slaba", Points: 0, Tags: []Tag{TagPoorSleepQuality}},
				{Value: "2", Label: "2 – Poor", LabelSL: "2 – Slaba", Points: 1, Tags: []Tag{TagPoorSleepQuality}},
				{Value: "3", Label: "3 – Okay", LabelSL: "3 – Zadovoljiva", Points: 2},
				{Value: "4", Label: "4 – Good", LabelSL: "4 – Dobra", Points: 3},
				{Value: "5", Label: "5 – Very good", LabelSL: "5 – Zelo dobra", Points: 4},
			},
		},
		{
			ID:      "screens_before_bed",
			Topic:   "Screens before bed",
			TopicSL: "Zasloni pred spanjem",
			Area:    AreaSleep,
			Kind:    KindSingleChoice,
			Text:    "How often do you use a phone, tablet or computer in the hour before bed?",
			TextSL:  "Kako pogosto v uri pred spanjem uporabljate telefon, tablico ali računalnik?",
			Options: []Option{
				{Value: "rarely", Label: "Rarely or never", LabelSL: "Redko ali nikoli", Points: 3},
				{Value: "sometimes", Label: "1–2 nights a week", LabelSL: "1–2 večera na teden", Points: 2},
				{Value: "often", Label: "3–5 nights a week", LabelSL: "3–5 večerov na teden", Points: 1, Tags: []Tag{TagScreensBeforeBed}},
				{Value: "daily", Label: "Almost every night", LabelSL: "Skoraj vsak večer", Points: 0, Tags: []Tag{TagScreensBeforeBed}},
			},
		},

		// --- Training ---
		{
			ID:      "training_sessions",
			Topic:   "Training sessions per week",
			TopicSL: "Treningi na teden",
			Area:    AreaTraining,
			Kind:    KindSingleChoice,
			Text:    "How many training sessions do you do in a typical week?",
			TextSL:  "Koliko treningov opravite v običajnem tednu?",
			Options: []Option{
				{Value: "0", Label: "None", LabelSL: "Nobenega", Points: 1, Tags: []Tag{TagNoTraining}},
				{Value: "1_2", Label: "1–2", LabelSL: "1–2", Points: 3},
				{Value: "3", Label: "3", LabelSL: "3", Points: 3},
				{Value: "4_5", Label: "4–5", LabelSL: "4–5", Points: 2},
				{Value: "6_plus", Label: "6 or more", LabelSL: "6 ali več", Points: 0, Tags: []Tag{TagHighTrainingVolume}},
			},
		},
		{
			ID:      "rest_days",
			Topic:   "Rest days per week",
			TopicSL: "Dnevi počitka na teden",
			Area:    AreaTraining,
			Kind:    KindSingleChoice,
			Text:    "How many full rest days do you take in a typical week?",
			TextSL:  "Koliko dni popolnega počitka si vzamete v običajnem tednu?",
			ShowIf:  &Condition{QuestionID: "training_sessions", Values: trainsOften},
			Options: []Option{
				{Value: "none", Label: "None", LabelSL: "Nobenega", Points: 0, Tags: []Tag{TagNoRestDays}},
				{Value: "one", Label: "One", LabelSL: "Enega", Points: 2},
				{Value: "two_plus", Label: "Two or more", LabelSL: "Dva ali več", Points: 3},
			},
		},
		{
			ID:      "training_intensity",
			Topic:   "Training intensity",
			TopicSL: "Intenzivnost treningov",
			Area:    AreaTraining,
			ShowIf:  &Condition{QuestionID: "training_sessions", Values: trainsAtAll},
			Kind:    KindSingleChoice,
			Text:    "How hard are most of your sessions?",
			TextSL:  "Kako naporni so večinoma vaši treningi?",
			Options: []Option{
				{Value: "mostly_easy", Label: "Mostly easy", LabelSL: "Večinoma lahki", Points: 3},
				{Value: "mixed", Label: "A mix of easy and hard", LabelSL: "Mešanica lahkih in napornih", Points: 3},
				{Value: "mostly_hard", Label: "Mostly hard", LabelSL: "Večinoma naporni", Points: 1, Tags: []Tag{TagHighIntensity}},
				{Value: "all_hard", Label: "Almost always all-out", LabelSL: "Skoraj vedno na polno", Points: 0, Tags: []Tag{TagHighIntensity}},
			},
		},
		{
			ID:      "recovery_routine",
			Topic:   "Easing off after hard sessions",
			TopicSL: "Umiritev po napornih treningih",
			Area:    AreaTraining,
			ShowIf:  &Condition{QuestionID: "training_sessions", Values: trainsAtAll},
			Kind:    KindSingleChoice,
			Text:    "After a hard session, how often do you cool down or take it easy the next day?",
			TextSL:  "Kako pogosto se po napornem treningu ohladite ali naslednji dan vzamete bolj umirjeno?",
			Options: []Option{
				{Value: "always", Label: "Always", LabelSL: "Vedno", Points: 3},
				{Value: "often", Label: "Often", LabelSL: "Pogosto", Points: 2},
				{Value: "rarely", Label: "Rarely", LabelSL: "Redko", Points: 1, Tags: []Tag{TagSkipsRecoveryRoutine}},
				{Value: "never", Label: "Never", LabelSL: "Nikoli", Points: 0, Tags: []Tag{TagSkipsRecoveryRoutine}},
			},
		},

		// --- Wellbeing ---
		{
			ID:      "energy_level",
			Topic:   "Daytime energy",
			TopicSL: "Energija čez dan",
			Area:    AreaWellbeing,
			Kind:    KindScale,
			Text:    "How much energy do you usually have during the day?",
			TextSL:  "Koliko energije imate običajno čez dan?",
			Options: []Option{
				{Value: "1", Label: "1 – Very little", LabelSL: "1 – Zelo malo", Points: 0, Tags: []Tag{TagLowEnergy}},
				{Value: "2", Label: "2 – Little", LabelSL: "2 – Malo", Points: 1, Tags: []Tag{TagLowEnergy}},
				{Value: "3", Label: "3 – Some", LabelSL: "3 – Nekaj", Points: 2},
				{Value: "4", Label: "4 – Plenty", LabelSL: "4 – Veliko", Points: 3},
				{Value: "5", Label: "5 – A lot", LabelSL: "5 – Zelo veliko", Points: 4},
			},
		},
		{
			// Added in v2, always asked: it keeps the shortest path (no
			// training) at 8 questions now that soreness is asked only of
			// people who train.
			ID:      "mood",
			Topic:   "Mood",
			TopicSL: "Razpoloženje",
			Area:    AreaWellbeing,
			Kind:    KindScale,
			Text:    "How is your mood in a typical week?",
			TextSL:  "Kakšno je vaše razpoloženje v običajnem tednu?",
			Options: []Option{
				{Value: "1", Label: "1 – Mostly low", LabelSL: "1 – Večinoma slabo", Points: 0, Tags: []Tag{TagLowMood}},
				{Value: "2", Label: "2 – Often low", LabelSL: "2 – Pogosto slabo", Points: 1, Tags: []Tag{TagLowMood}},
				{Value: "3", Label: "3 – Mixed", LabelSL: "3 – Mešano", Points: 2},
				{Value: "4", Label: "4 – Mostly good", LabelSL: "4 – Večinoma dobro", Points: 3},
				{Value: "5", Label: "5 – Very good", LabelSL: "5 – Zelo dobro", Points: 4},
			},
		},
		{
			// A v1 question, asked only of people who train since v2: the
			// question is about soreness after training.
			ID:      "muscle_soreness",
			Topic:   "Soreness lasting over two days",
			TopicSL: "Boleče mišice več kot dva dni",
			Area:    AreaWellbeing,
			ShowIf:  &Condition{QuestionID: "training_sessions", Values: trainsAtAll},
			Kind:    KindSingleChoice,
			Text:    "How often are your muscles still sore more than two days after training?",
			TextSL:  "Kako pogosto so vaše mišice boleče še več kot dva dni po treningu?",
			Options: []Option{
				{Value: "never", Label: "Never", LabelSL: "Nikoli", Points: 3},
				{Value: "sometimes", Label: "Sometimes", LabelSL: "Včasih", Points: 2},
				{Value: "often", Label: "Often", LabelSL: "Pogosto", Points: 1, Tags: []Tag{TagPersistentSoreness}},
				{Value: "almost_always", Label: "Almost always", LabelSL: "Skoraj vedno", Points: 0, Tags: []Tag{TagPersistentSoreness}},
			},
		},

		// --- Stress ---
		{
			ID:      "stress_level",
			Topic:   "Stress",
			TopicSL: "Stres",
			Area:    AreaStress,
			Kind:    KindScale,
			Text:    "How stressed do you feel in a typical week?",
			TextSL:  "Koliko stresa občutite v običajnem tednu?",
			Options: []Option{
				{Value: "1", Label: "1 – Not at all", LabelSL: "1 – Nič", Points: 4},
				{Value: "2", Label: "2 – A little", LabelSL: "2 – Malo", Points: 3},
				{Value: "3", Label: "3 – Moderately", LabelSL: "3 – Zmerno", Points: 2},
				{Value: "4", Label: "4 – Very", LabelSL: "4 – Veliko", Points: 1, Tags: []Tag{TagHighStress}},
				{Value: "5", Label: "5 – Extremely", LabelSL: "5 – Izjemno veliko", Points: 0, Tags: []Tag{TagHighStress}},
			},
		},
		{
			ID:      "unwind_time",
			Topic:   "Time to unwind",
			TopicSL: "Čas za sprostitev",
			Area:    AreaStress,
			Kind:    KindSingleChoice,
			Text:    "How often do you take time to unwind, for example a walk, a hobby or time with friends?",
			TextSL:  "Kako pogosto si vzamete čas za sprostitev, na primer za sprehod, hobi ali druženje s prijatelji?",
			Options: []Option{
				{Value: "daily", Label: "Every day", LabelSL: "Vsak dan", Points: 3},
				{Value: "few_times_week", Label: "A few times a week", LabelSL: "Nekajkrat na teden", Points: 2},
				{Value: "once_week", Label: "About once a week", LabelSL: "Približno enkrat na teden", Points: 1, Tags: []Tag{TagLittleDowntime}},
				{Value: "rarely", Label: "Rarely", LabelSL: "Redko", Points: 0, Tags: []Tag{TagLittleDowntime}},
			},
		},
	}
}

// DefaultBank returns the quiz's question bank. It panics if the built-in
// content is invalid; the tests make sure it never is.
func DefaultBank() *Bank {
	b, err := NewBank(defaultQuestions())
	if err != nil {
		panic("quiz: invalid built-in question bank: " + err.Error())
	}
	return b
}
