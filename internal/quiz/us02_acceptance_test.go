package quiz

import (
	"strings"
	"testing"
)

// Acceptance tests for US-02: "Answer the questions" (docs/user-stories.md).
//
// One test per acceptance criterion, named after it. A criterion that cannot
// be checked at this layer yet is skipped with the story that will cover it,
// so `go test -v` shows the gap instead of hiding it.

// fullRuns returns every sequence of questions a user can be asked: one per
// path through the branches (US-03), so every test below covers every path.
func fullRuns(t *testing.T) [][]Question {
	t.Helper()
	bank := DefaultBank()
	var runs [][]Question
	for _, p := range allPaths(t, bank) {
		run := make([]Question, 0, len(p.answers))
		for _, id := range p.questionIDs() {
			q, _ := bank.Question(id)
			run = append(run, q)
		}
		runs = append(runs, run)
	}
	return runs
}

func runIDs(run []Question) string {
	ids := make([]string, len(run))
	for i, q := range run {
		ids[i] = q.ID
	}
	return strings.Join(ids, " → ")
}

// AC: A full run has 8–12 questions in total (branching included).
func TestUS02_FullRunHas8To12Questions(t *testing.T) {
	for _, run := range fullRuns(t) {
		if n := len(run); n < MinQuestions || n > MaxQuestions {
			t.Errorf("run has %d questions, want %d-%d: %s", n, MinQuestions, MaxQuestions, runIDs(run))
		}
	}
}

// AC: All 4 areas are covered: sleep, training, wellbeing, stress.
func TestUS02_EveryRunCoversAllFourAreas(t *testing.T) {
	if len(Areas) != 4 {
		t.Fatalf("there are %d areas, the story requires exactly 4", len(Areas))
	}
	for _, run := range fullRuns(t) {
		seen := make(map[Area]bool)
		for _, q := range run {
			seen[q.Area] = true
		}
		for _, a := range Areas {
			if !seen[a] {
				t.Errorf("area %q is never asked in run: %s", a, runIDs(run))
			}
		}
	}
}

// AC: One question per screen, with a progress indicator (e.g. "4 / 10").
func TestUS02_OneQuestionPerScreenWithProgress(t *testing.T) {
	t.Skip("not testable in the domain: Run.Step gives one question with progress (US-10); " +
		"the frontend shows it one per screen: internal/frontend/us02_acceptance_test.go")
}

// AC: Answers are single choice or a scale (no free text).
func TestUS02_AnswersAreSingleChoiceOrScale(t *testing.T) {
	for _, run := range fullRuns(t) {
		for _, q := range run {
			if q.Kind != KindSingleChoice && q.Kind != KindScale {
				t.Errorf("question %q has kind %q, want single choice or scale", q.ID, q.Kind)
			}
			if len(q.Options) < 2 {
				t.Errorf("question %q has %d options; a closed question needs at least 2", q.ID, len(q.Options))
			}
		}
	}
}

// AC: A typical run takes 2–3 minutes.
//
// Estimated as reading time at 200 words a minute plus 3 seconds to decide
// each answer. Every run must fit in 3 minutes; this stops questions from
// growing into paragraphs. There is no lower bound: a quick reader finishing
// sooner is fine.
func TestUS02_RunTakesAtMostThreeMinutes(t *testing.T) {
	const (
		wordsPerSecond     = 200.0 / 60
		secondsPerDecision = 3.0
		budgetSeconds      = 180.0
	)
	for _, run := range fullRuns(t) {
		total := 0.0
		for _, q := range run {
			words := len(strings.Fields(q.Text))
			for _, o := range q.Options {
				words += len(strings.Fields(o.Label))
			}
			total += float64(words)/wordsPerSecond + secondsPerDecision
		}
		if total > budgetSeconds {
			t.Errorf("estimated run time is %.0f s, want at most %.0f s: %s", total, budgetSeconds, runIDs(run))
		}
	}
}
