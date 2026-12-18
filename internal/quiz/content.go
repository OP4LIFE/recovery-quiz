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
	TagHighStress           Tag = "high_stress"
	TagLittleDowntime       Tag = "little_downtime"
)

// KnownTags lists every tag the content may use, in a fixed order.
var KnownTags = []Tag{
	TagShortSleep, TagPoorSleepQuality, TagScreensBeforeBed,
	TagNoTraining, TagHighTrainingVolume, TagNoRestDays, TagHighIntensity, TagSkipsRecoveryRoutine,
	TagLowEnergy, TagPersistentSoreness,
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
			ID:    "sleep_hours",
			Topic: "Sleep per night",
			Area:  AreaSleep,
			Kind:  KindSingleChoice,
			Text:  "On a typical night, how many hours do you sleep?",
			Options: []Option{
				{Value: "under_6", Label: "Under 6 hours", Points: 0, Tags: []Tag{TagShortSleep}},
				{Value: "6_to_7", Label: "6–7 hours", Points: 1, Tags: []Tag{TagShortSleep}},
				{Value: "7_to_9", Label: "7–9 hours", Points: 3},
				{Value: "over_9", Label: "More than 9 hours", Points: 2},
			},
		},
		{
			ID:    "sleep_quality",
			Topic: "Sleep quality",
			Area:  AreaSleep,
			Kind:  KindScale,
			Text:  "How would you rate the quality of your sleep?",
			Options: []Option{
				{Value: "1", Label: "1 – Very poor", Points: 0, Tags: []Tag{TagPoorSleepQuality}},
				{Value: "2", Label: "2 – Poor", Points: 1, Tags: []Tag{TagPoorSleepQuality}},
				{Value: "3", Label: "3 – Okay", Points: 2},
				{Value: "4", Label: "4 – Good", Points: 3},
				{Value: "5", Label: "5 – Very good", Points: 4},
			},
		},
		{
			ID:    "screens_before_bed",
			Topic: "Screens before bed",
			Area:  AreaSleep,
			Kind:  KindSingleChoice,
			Text:  "How often do you use a phone, tablet or computer in the hour before bed?",
			Options: []Option{
				{Value: "rarely", Label: "Rarely or never", Points: 3},
				{Value: "sometimes", Label: "1–2 nights a week", Points: 2},
				{Value: "often", Label: "3–5 nights a week", Points: 1, Tags: []Tag{TagScreensBeforeBed}},
				{Value: "daily", Label: "Almost every night", Points: 0, Tags: []Tag{TagScreensBeforeBed}},
			},
		},

		// --- Training ---
		{
			ID:    "training_sessions",
			Topic: "Training sessions per week",
			Area:  AreaTraining,
			Kind:  KindSingleChoice,
			Text:  "How many training sessions do you do in a typical week?",
			Options: []Option{
				{Value: "0", Label: "None", Points: 1, Tags: []Tag{TagNoTraining}},
				{Value: "1_2", Label: "1–2", Points: 3},
				{Value: "3", Label: "3", Points: 3},
				{Value: "4_5", Label: "4–5", Points: 2},
				{Value: "6_plus", Label: "6 or more", Points: 0, Tags: []Tag{TagHighTrainingVolume}},
			},
		},
		{
			ID:     "rest_days",
			Topic:  "Rest days per week",
			Area:   AreaTraining,
			Kind:   KindSingleChoice,
			Text:   "How many full rest days do you take in a typical week?",
			ShowIf: &Condition{QuestionID: "training_sessions", Values: trainsOften},
			Options: []Option{
				{Value: "none", Label: "None", Points: 0, Tags: []Tag{TagNoRestDays}},
				{Value: "one", Label: "One", Points: 2},
				{Value: "two_plus", Label: "Two or more", Points: 3},
			},
		},
		{
			ID:     "training_intensity",
			Topic:  "Training intensity",
			Area:   AreaTraining,
			ShowIf: &Condition{QuestionID: "training_sessions", Values: trainsAtAll},
			Kind:   KindSingleChoice,
			Text:   "How hard are most of your sessions?",
			Options: []Option{
				{Value: "mostly_easy", Label: "Mostly easy", Points: 3},
				{Value: "mixed", Label: "A mix of easy and hard", Points: 3},
				{Value: "mostly_hard", Label: "Mostly hard", Points: 1, Tags: []Tag{TagHighIntensity}},
				{Value: "all_hard", Label: "Almost always all-out", Points: 0, Tags: []Tag{TagHighIntensity}},
			},
		},
		{
			ID:     "recovery_routine",
			Topic:  "Easing off after hard sessions",
			Area:   AreaTraining,
			ShowIf: &Condition{QuestionID: "training_sessions", Values: trainsAtAll},
			Kind:   KindSingleChoice,
			Text:   "After a hard session, how often do you cool down or take it easy the next day?",
			Options: []Option{
				{Value: "always", Label: "Always", Points: 3},
				{Value: "often", Label: "Often", Points: 2},
				{Value: "rarely", Label: "Rarely", Points: 1, Tags: []Tag{TagSkipsRecoveryRoutine}},
				{Value: "never", Label: "Never", Points: 0, Tags: []Tag{TagSkipsRecoveryRoutine}},
			},
		},

		// --- Wellbeing ---
		{
			ID:    "energy_level",
			Topic: "Daytime energy",
			Area:  AreaWellbeing,
			Kind:  KindScale,
			Text:  "How much energy do you usually have during the day?",
			Options: []Option{
				{Value: "1", Label: "1 – Very little", Points: 0, Tags: []Tag{TagLowEnergy}},
				{Value: "2", Label: "2 – Little", Points: 1, Tags: []Tag{TagLowEnergy}},
				{Value: "3", Label: "3 – Some", Points: 2},
				{Value: "4", Label: "4 – Plenty", Points: 3},
				{Value: "5", Label: "5 – A lot", Points: 4},
			},
		},
		{
			ID:    "muscle_soreness",
			Topic: "Soreness lasting over two days",
			Area:  AreaWellbeing,
			Kind:  KindSingleChoice,
			Text:  "How often are your muscles still sore more than two days after training?",
			Options: []Option{
				{Value: "never", Label: "Never", Points: 3},
				{Value: "sometimes", Label: "Sometimes", Points: 2},
				{Value: "often", Label: "Often", Points: 1, Tags: []Tag{TagPersistentSoreness}},
				{Value: "almost_always", Label: "Almost always", Points: 0, Tags: []Tag{TagPersistentSoreness}},
			},
		},

		// --- Stress ---
		{
			ID:    "stress_level",
			Topic: "Stress",
			Area:  AreaStress,
			Kind:  KindScale,
			Text:  "How stressed do you feel in a typical week?",
			Options: []Option{
				{Value: "1", Label: "1 – Not at all", Points: 4},
				{Value: "2", Label: "2 – A little", Points: 3},
				{Value: "3", Label: "3 – Moderately", Points: 2},
				{Value: "4", Label: "4 – Very", Points: 1, Tags: []Tag{TagHighStress}},
				{Value: "5", Label: "5 – Extremely", Points: 0, Tags: []Tag{TagHighStress}},
			},
		},
		{
			ID:    "unwind_time",
			Topic: "Time to unwind",
			Area:  AreaStress,
			Kind:  KindSingleChoice,
			Text:  "How often do you take time to unwind, for example a walk, a hobby or time with friends?",
			Options: []Option{
				{Value: "daily", Label: "Every day", Points: 3},
				{Value: "few_times_week", Label: "A few times a week", Points: 2},
				{Value: "once_week", Label: "About once a week", Points: 1, Tags: []Tag{TagLittleDowntime}},
				{Value: "rarely", Label: "Rarely", Points: 0, Tags: []Tag{TagLittleDowntime}},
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
