package readmecheck

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// TestStorySummaryStatus keeps the Status column of the summary table in
// docs/user-stories.md, and the Progress line under it, in step with the
// stories' ticked boxes: Done when every box is ticked, Partly done when some
// are, Not started when none are or the story has none.
func TestStorySummaryStatus(t *testing.T) {
	doc := read(t, "docs/user-stories.md")

	ticked, open := map[string]int{}, map[string]int{}
	story := regexp.MustCompile(`^### (US-\d+) `)
	current := ""
	for _, l := range strings.Split(doc, "\n") {
		if m := story.FindStringSubmatch(l); m != nil {
			current = m[1]
			continue
		}
		if strings.HasPrefix(l, "## ") {
			current = ""
		}
		switch {
		case current == "":
		case strings.HasPrefix(l, "- [x]"):
			ticked[current]++
		case strings.HasPrefix(l, "- [ ]"):
			open[current]++
		}
	}

	rows := regexp.MustCompile(`(?m)^\| (US-\d+) \| [^|]+ \| [^|]+ \| ([^|]+) \| (MVP|Later) \|$`).FindAllStringSubmatch(doc, -1)
	if len(rows) == 0 {
		t.Fatal("no stories in the summary table of docs/user-stories.md")
	}
	done, total := map[string]int{}, map[string]int{}
	for _, r := range rows {
		id, got, priority := r[1], strings.TrimSpace(r[2]), r[3]
		want := "Not started"
		switch {
		case ticked[id] > 0 && open[id] == 0:
			want = "Done"
		case ticked[id] > 0:
			want = "Partly done"
		}
		if got != want {
			t.Errorf("%s: Status is %q, want %q (%d of %d criteria ticked)", id, got, want, ticked[id], ticked[id]+open[id])
		}
		total[priority]++
		if (priority == "MVP" && want == "Done") || (priority == "Later" && want != "Not started") {
			done[priority]++
		}
	}

	progress := fmt.Sprintf("**Progress:** MVP %d of %d done · Later %d of %d started",
		done["MVP"], total["MVP"], done["Later"], total["Later"])
	if !strings.Contains(doc, "\n"+progress+"\n") {
		t.Errorf("docs/user-stories.md has no line %q under the summary", progress)
	}
}
